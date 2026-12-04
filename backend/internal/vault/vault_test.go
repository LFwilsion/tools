package vault

import (
	"bytes"
	"encoding/base32"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testVault(t *testing.T) (*Store, string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "OTP vault #1.db")
	key := bytes.Repeat([]byte{0x53}, 32)
	s, err := Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path, key
}

func TestTOTPReferenceVectors(t *testing.T) {
	s, _, _ := testVault(t)
	for _, tc := range []struct{ alg, seed, want string }{
		{"SHA1", "12345678901234567890", "94287082"},
		{"SHA256", "12345678901234567890123456789012", "46119246"},
		{"SHA512", "1234567890123456789012345678901234567890123456789012345678901234", "90693936"},
	} {
		seed := base32.StdEncoding.EncodeToString([]byte(tc.seed))
		u := "otpauth://totp/Example:" + tc.alg + "?secret=" + seed + "&digits=8&algorithm=" + tc.alg
		if err := s.Add(Input{URI: u}); err != nil {
			t.Fatal(err)
		}
		entries, err := s.List(time.Unix(59, 0))
		if err != nil {
			t.Fatal(err)
		}
		var matched bool
		for _, e := range entries {
			if e.Account == tc.alg {
				matched = true
				if e.Code != tc.want || e.ExpiresAt != 60 || e.Period != 30 {
					t.Fatalf("%s produced %+v", tc.alg, e)
				}
			}
		}
		if !matched {
			t.Fatal("missing account", tc.alg)
		}
	}
}

var sampleSeed = base32.StdEncoding.EncodeToString([]byte("synthetic sample"))
var uriA = "otpauth://totp/Test:alice?secret=" + sampleSeed
var uriB = "otpauth://totp/Test:alice?secret=" + base32.StdEncoding.EncodeToString([]byte("different sample"))

func TestPreviewImport(t *testing.T) {
	s, _, _ := testVault(t)
	uris := []string{uriA, uriA, uriB}
	c, err := s.Preview(uris)
	if err != nil || len(c) != 3 || c[0].Status != "new" || c[1].Status != "duplicate" || c[2].Status != "conflict" {
		t.Fatalf("preview %+v, %v", c, err)
	}
	if _, err = s.Import(uris, []Selection{{Index: 0}, {Index: 2}}); err == nil {
		t.Fatal("accepted unconfirmed conflict")
	}
	if entries, err := s.List(time.Now()); err != nil || len(entries) != 0 {
		t.Fatal("partial import")
	}
	n, err := s.Import(uris, []Selection{{Index: 0}, {Index: 2, AllowConflict: true}})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if c, err = s.Preview([]string{uriB}); err != nil || c[0].Status != "duplicate" {
		t.Fatal(c, err)
	}
	if n, err = s.Import(uris, []Selection{{Index: 0, AllowConflict: true}}); n != 0 || (err != nil && !errors.Is(err, ErrDuplicate)) {
		t.Fatal(n, err)
	}
}

func TestVaultAtRestAndCRUD(t *testing.T) {
	s, path, key := testVault(t)
	secret := sampleSeed
	issuer, account := "private-company", "private-user"
	in := Input{Issuer: &issuer, Account: &account, Secret: secret}
	if err := s.Add(in); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(in); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	entries, err := s.List(time.Unix(60, 0))
	if err != nil || len(entries) != 1 || entries[0].ExpiresAt != 90 {
		t.Fatal(entries, err)
	}
	id := entries[0].ID
	if err = s.Update(id, "next-issuer", "next-user", ""); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	seed, _ := base32.StdEncoding.DecodeString(secret)
	for _, value := range [][]byte{[]byte(secret), seed, []byte(issuer), []byte(account), []byte("next-user")} {
		if bytes.Contains(raw, value) {
			t.Fatal("plaintext found in database")
		}
	}
	if other, err := Open(path, bytes.Repeat([]byte{1}, 32)); err == nil {
		other.Close()
		t.Fatal("wrong key accepted")
	}
	s, err = Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	entries, err = s.List(time.Now())
	if err != nil || len(entries) != 1 || entries[0].Account != "next-user" {
		t.Fatal(entries, err)
	}
	if err = s.Delete(id); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(id); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestBadInputHidesSecrets(t *testing.T) {
	s, _, _ := testVault(t)
	const bad = "sensitive-invalid+seed"
	for _, uri := range []string{"otpauth://totp/Example?secret=" + bad, "otpauth://totp/%ZZ?secret=" + bad, "otpauth://hotp/user?secret=" + bad, "otpauth-migration://offline?data=" + bad} {
		_, err := s.Preview([]string{uri})
		if !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), bad) {
			t.Fatalf("unexpected error %v", err)
		}
		if strings.Contains(uri, "hotp") && !strings.Contains(strings.ToLower(err.Error()), "unsupported") {
			t.Fatal(err)
		}
	}
}
