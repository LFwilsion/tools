package vault

import (
	"bytes"
	"encoding/base32"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAuthenticationAndFreshNonce(t *testing.T) {
	s, _, _ := testVault(t)
	if err := s.Add(Input{URI: uriA}); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Input{URI: strings.Replace(uriB, "alice", "bob", 1)}); err != nil {
		t.Fatal(err)
	}
	entries, err := s.List(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	id := entries[0].ID
	readPayload := func() []byte {
		var blob []byte
		if err := s.db.QueryRow(`SELECT payload FROM vault_entries WHERE id=?`, id).Scan(&blob); err != nil {
			t.Fatal(err)
		}
		return blob
	}
	before := readPayload()
	if err := s.Update(id, entries[0].Issuer, entries[0].Account, ""); err != nil {
		t.Fatal(err)
	}
	after := readPayload()
	if bytes.Equal(before[:12], after[:12]) {
		t.Fatal("nonce reused for a rewrite")
	}
	if _, err = s.db.Exec(`UPDATE vault_entries SET payload=? WHERE id=?`, after, entries[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.List(time.Now()); !errors.Is(err, errIntegrity) {
		t.Fatal("accepted ciphertext copied between rows")
	}
	after[len(after)-1] ^= 1
	if _, err = s.db.Exec(`UPDATE vault_entries SET payload=? WHERE id=?`, after, id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.List(time.Now()); !errors.Is(err, errIntegrity) {
		t.Fatal("accepted a modified ciphertext")
	}
}

func TestConcurrentImportAfterPreview(t *testing.T) {
	a, path, key := testVault(t)
	b, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	batch := []string{uriA}
	selected := []Selection{{Index: 0}}
	if _, err = a.Preview([]string{uriB}); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	type result struct {
		n   int
		err error
	}
	results := make(chan result, 2)
	for _, s := range []*Store{a, b} {
		go func() { <-start; n, err := s.Import(batch, selected); results <- result{n, err} }()
	}
	close(start)
	total := 0
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		total += r.n
	}
	if total != 1 {
		t.Fatal("insert count", total)
	}
	if n, err := a.Import([]string{uriB}, selected); n != 0 || !errors.Is(err, ErrInvalid) {
		t.Fatal("stale preview permitted a conflict", n, err)
	}
	for _, bad := range [][]Selection{{{Index: -1}}, {{Index: 1}}, {{Index: 0}, {Index: 0}}} {
		if _, err = a.Import(batch, bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted invalid selection")
		}
	}
}

func TestPeriodAndManualNormalization(t *testing.T) {
	s, _, _ := testVault(t)
	seed := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	uri := "otpauth://totp/Example%3A%20user%2Btag%40test.invalid?issuer=Example&secret=" + seed + "&period=60"
	if err := s.Add(Input{URI: uri}); err != nil {
		t.Fatal(err)
	}
	entries, err := s.List(time.Unix(60, 0))
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	e := entries[0]
	if e.Issuer != "Example" || e.Account != "user+tag@test.invalid" || e.Period != 60 || e.ExpiresAt != 120 || e.Code != "287082" {
		t.Fatal(e)
	}
	manual := " manual "
	if err = s.Add(Input{Account: &manual, Secret: strings.ToLower(seed[:4] + " " + seed[4:])}); err != nil {
		t.Fatal(err)
	}
	entries, err = s.List(time.Unix(59, 0))
	if err != nil || len(entries) != 2 || entries[1].Account != "manual" || entries[1].Code != "287082" {
		t.Fatal(entries, err)
	}
	if err = s.Update(100, "a", "b", ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
