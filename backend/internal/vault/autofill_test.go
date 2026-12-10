package vault

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

func TestNormalizeOrigin(t *testing.T) {
	for input, want := range map[string]string{
		"HTTPS://Example.COM:443/":   "https://example.com",
		"https://example.com:8443":   "https://example.com:8443",
		"http://127.0.0.2":           "http://127.0.0.2",
		"http://LOCALHOST:80/":       "http://localhost",
		"http://127.0.0.1:8080/":     "http://127.0.0.1:8080",
		"http://[::1]":               "http://[::1]",
		"https://[2001:db8::1]:8443": "https://[2001:db8::1]:8443",
	} {
		if got, err := normalizeOrigin(input); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "example.com", "ftp://localhost", "http://example.com", "http://128.0.0.2", "http://localhost.", "http://127.1", "http://2130706433", "http://[localhost]", "http://[127.0.0.1]", "https://", "https://user@example.com", "https://@example.com", "https://*.example.com", "https://example.com/x", "https://example.com//", "https://example.com/%2F", "https://example.com/?", "https://example.com/#", "https://example.com:65536", "https://example.com:", "https://example.com:abc", "https://a:b:c", "https://[::1%25lo0]", "https://[::1]extra"} {
		if _, err := normalizeOrigin(input); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestScopedRulesDoNotAliasEscapedReservedCharacters(t *testing.T) {
	for _, prefix := range []string{"https://route.example/", "https://route.example/shell#/"} {
		rules, err := normalizeRules([]Rule{{URL: prefix + "foo%3bbar", Mode: ruleExact}})
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := parsePage(prefix + "foo%3Bbar")
		if err != nil || rulePriority(rules[0], encoded) == 0 {
			t.Fatal("canonical escapes must match irrespective of hex case")
		}
		literal, err := parsePage(prefix + "foo;bar")
		if err != nil || rulePriority(rules[0], literal) != 0 {
			t.Fatal("encoded delimiters must not match a different literal page")
		}
	}
}

func TestLegacyAndSelectedAutofillRecord(t *testing.T) {
	s, path, _ := testVault(t)
	now := time.Unix(59, 0)
	// Use the original JSON field names, AAD and ciphertext layout.
	old := []byte(`{"Issuer":"Legacy","Account":"user","Seed":"MTIzNDU2Nzg5MDEyMzQ1Njc4OTA=","Algorithm":"SHA1","Digits":6,"Period":30}`)
	blob := s.aead.Seal(nil, nil, old, s.aad(1))
	if _, err := s.db.Exec(`INSERT INTO vault_entries(id,payload) VALUES(1,?)`, blob); err != nil {
		t.Fatal(err)
	}
	entries, err := s.List(now)
	if err != nil || len(entries) != 1 || entries[0].Code != "287082" || entries[0].Origins == nil || len(entries[0].Origins) != 0 {
		t.Fatal(entries, err)
	}
	const origin = "https://vault-user.example"
	if _, err = s.AutofillCode(1, origin, now); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err = s.Add(Input{URI: uriA, Origins: []string{origin, origin + "/"}}); err != nil {
		t.Fatal(err)
	}
	if err = s.Add(Input{URI: uriA, Origins: []string{"https://other.example"}}); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	if n, err := s.Import([]string{uriA, uriB}, []Selection{{Index: 0}, {Index: 1, AllowConflict: true}}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	entries, err = s.List(now)
	if err != nil || len(entries) != 3 || !slices.Equal(entries[1].Origins, []string{origin}) || len(entries[2].Origins) != 0 {
		t.Fatal(entries, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(origin)) {
		t.Fatal("origin stored in plaintext", err)
	}
	code, err := s.AutofillCode(entries[1].ID, origin, now)
	if err != nil || code.Code != entries[1].Code || code.ExpiresAt != entries[1].ExpiresAt || code.ServerTime != now.Unix() {
		t.Fatal(code, err)
	}
	// An unreadable row could contain higher priority rules: fail closed.
	if _, err = s.db.Exec(`UPDATE vault_entries SET payload=X'00' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AutofillCode(entries[1].ID, origin, now); !errors.Is(err, errIntegrity) {
		t.Fatal(err)
	}
}
