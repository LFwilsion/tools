package vault

import (
	"bytes"
	"encoding/base64"
	"reflect"
	"testing"
	"time"
)

func TestMnemonicPhysicalDeletion(t *testing.T) {
	s, path, key := testVault(t)
	encode := func(n int) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, n)) }
	config := MnemonicConfig{Mode: "pin", Salt: encode(16), MnemonicEnvelope: MnemonicEnvelope{IV: encode(12), Ciphertext: encode(48)}}
	if err := s.SetupMnemonics(config); err != nil {
		t.Fatal(err)
	}
	ids := []string{"00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"}
	for _, id := range ids {
		in := MnemonicInput{MnemonicSummary: MnemonicSummary{ID: id, Platform: "fixture", Account: "fixture", Count: 1}, MnemonicEnvelope: MnemonicEnvelope{IV: encode(12), Ciphertext: encode(256)}}
		if err := s.AddMnemonic(in); err != nil {
			t.Fatal(err)
		}
	}
	// Force the second physical delete to fail after the first succeeds, regardless of ID order.
	if _, err := s.db.Exec(`CREATE TRIGGER fixture_delete_failure BEFORE DELETE ON mnemonic_entries WHEN (SELECT COUNT(*) FROM mnemonic_entries)=1 BEGIN SELECT RAISE(ABORT, 'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMnemonics(ids); err == nil {
		t.Fatal("expected transaction failure")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM mnemonic_entries`).Scan(&count); err != nil || count != 2 {
		t.Fatal("partial deletion", count, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fixture_delete_failure`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMnemonics(append(ids, ids[0])); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM mnemonic_entries`).Scan(&count); err != nil || count != 0 {
		t.Fatal("rows remain", count, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	list, err := reopened.ListMnemonics()
	if err != nil || len(list.Entries) != 0 || !reflect.DeepEqual(list.Config, &config) {
		t.Fatal("deletion/config did not persist", err)
	}
}

func TestMnemonicLegacyDatabaseMigration(t *testing.T) {
	legacy, path, key := testVault(t)
	if err := legacy.Add(Input{URI: uriA}); err != nil {
		t.Fatal(err)
	}
	// Reproduce the pre-mnemonic database layout with a real encrypted fixture record.
	if _, err := legacy.db.Exec(`DROP TABLE IF EXISTS mnemonic_entries; DROP TABLE IF EXISTS mnemonic_config; DROP TABLE IF EXISTS mnemonic_pin_config`); err != nil {
		t.Fatal(err)
	}
	readOriginal := func(s *Store) (binding, payload []byte) {
		t.Helper()
		if err := s.db.QueryRow(`SELECT key_check,payload FROM vault_meta,vault_entries WHERE vault_meta.id=1 AND vault_entries.id=1`).Scan(&binding, &payload); err != nil {
			t.Fatal(err)
		}
		return
	}
	originalBinding, originalPayload := readOriginal(legacy)
	now := time.Unix(120, 0)
	original, err := legacy.List(now)
	if err != nil || len(original) != 1 {
		t.Fatal("invalid fixture", err)
	}
	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}
	open := func() *Store {
		t.Helper()
		s, err := Open(path, key)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	migrated := open()
	empty, err := migrated.ListMnemonics()
	if err != nil || empty.Config != nil || empty.Entries == nil || len(empty.Entries) != 0 {
		t.Fatal("migration must start unconfigured", err)
	}
	encode := func(n int, b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, n)) }
	config := MnemonicConfig{Mode: "pin", Salt: encode(16, 1), MnemonicEnvelope: MnemonicEnvelope{IV: encode(12, 2), Ciphertext: encode(48, 3)}}
	if err = migrated.SetupMnemonics(config); err != nil {
		t.Fatal(err)
	}
	entry := MnemonicInput{MnemonicSummary: MnemonicSummary{ID: "7a6fb078-60ae-4bae-b8f6-c06a4c78c6be", Platform: "fixture", Account: "account", Count: 1}, MnemonicEnvelope: MnemonicEnvelope{IV: encode(12, 4), Ciphertext: encode(32, 5)}}
	if err = migrated.AddMnemonic(entry); err != nil {
		t.Fatal(err)
	}
	if err = migrated.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := open()
	binding, payload := readOriginal(reopened)
	if !bytes.Equal(binding, originalBinding) || !bytes.Equal(payload, originalPayload) {
		t.Fatal("migration changed legacy ciphertext")
	}
	existing, err := reopened.List(now)
	if err != nil || !reflect.DeepEqual(existing, original) {
		t.Fatal("legacy credential failed round trip", err)
	}
	got, err := reopened.ListMnemonics()
	if err != nil || !reflect.DeepEqual(got, MnemonicList{Config: &config, Entries: []MnemonicSummary{entry.MnemonicSummary}}) {
		t.Fatal("mnemonic configuration or metadata changed on reopen", err)
	}
	envelope, err := reopened.GetMnemonic(entry.ID)
	if err != nil || envelope != entry.MnemonicEnvelope {
		t.Fatal("mnemonic envelope changed on reopen", err)
	}
}
