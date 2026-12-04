package vault

import (
	"bytes"
	"encoding/base64"
	"reflect"
	"testing"
	"time"
)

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
