package vault

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func integer(dst []byte, field, value uint64) []byte {
	dst = binary.AppendUvarint(dst, field<<3)
	return binary.AppendUvarint(dst, value)
}

func message(dst []byte, field uint64, value []byte) []byte {
	dst = binary.AppendUvarint(dst, field<<3|2)
	dst = binary.AppendUvarint(dst, uint64(len(value)))
	return append(dst, value...)
}

func sampleAccount(name string, kind uint64) []byte {
	p := message(nil, 1, []byte("12345678901234567890123456789012"))
	p = message(p, 2, []byte(name))
	p = message(p, 3, []byte("Example"))
	p = integer(p, 4, 2)
	p = integer(p, 5, 2)
	return integer(p, 6, kind)
}

func partData(id int32, size, index uint64, accounts ...[]byte) []byte {
	var p []byte
	for _, a := range accounts {
		p = message(p, 1, a)
	}
	p = integer(p, 2, 1)
	p = integer(p, 3, size)
	if index != 0 {
		p = integer(p, 4, index)
	}
	return integer(p, 5, uint64(int64(id)))
}

func migrationURI(data []byte) string {
	return "otpauth-migration://offline?data=" + url.QueryEscape(base64.StdEncoding.EncodeToString(data))
}

func TestMigrationParts(t *testing.T) {
	s, _, _ := testVault(t)
	a := sampleAccount("Example:alice", 2)
	b := sampleAccount("bob", 2)
	c := sampleAccount("carol", 2)
	first := migrationURI(partData(-123456, 2, 0, a, b))
	second := migrationURI(partData(-123456, 2, 1, c))
	uris := []string{second, first}
	items, err := s.Preview(uris)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatal(items)
	}
	for i, name := range []string{"alice", "bob", "carol"} {
		if items[i].Index != i || items[i].Issuer != "Example" || items[i].Account != name || items[i].Status != "new" || len(items[i].Rules) != 0 || items[i].CanMerge {
			t.Fatal(items)
		}
	}
	// Use the preview indexes after the multipart parser restores the part order.
	n, err := s.Import(uris, []Selection{{Index: 2}, {Index: 0}})
	if n != 2 || err != nil {
		t.Fatal(n, err)
	}
	es, err := s.List(time.Unix(59, 0))
	if err != nil || len(es) != 2 || es[0].Account != "alice" || es[1].Account != "carol" || es[0].Code != "46119246" {
		t.Fatal(es, err)
	}
	for _, bad := range [][]string{{first}, {second, second}, {first, migrationURI(partData(123456, 2, 1, c))}, {first, migrationURI(partData(-123456, 3, 1, c))}, {migrationURI(partData(1, 2, 2, a))}, {first, second, migrationURI(partData(-123456, 1, 0, c))}} {
		if _, err = s.Preview(bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted inconsistent or incomplete batch")
		}
	}
}

func TestMigrationV2(t *testing.T) {
	// V2's digit-count enum includes SEVEN and entries can carry a unique ID.
	account := message(nil, 1, []byte("12345678901234567890"))
	account = message(account, 2, []byte("fixture"))
	account = integer(account, 4, 1)
	account = integer(account, 5, 3)
	account = integer(account, 6, 2)
	account = message(account, 8, []byte("fixture-id"))
	part := func(version, size, index uint64, entry []byte) string {
		payload := integer(message(nil, 1, entry), 2, version)
		payload = integer(payload, 3, size)
		payload = integer(payload, 4, index)
		return migrationURI(integer(payload, 5, 42))
	}
	s, _, _ := testVault(t)
	single := []string{part(2, 1, 0, sampleAccount("single", 2))}
	if _, err := s.Preview(single); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Import(single, []Selection{{Index: 0}}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	first := part(2, 2, 0, account)
	second := part(2, 2, 1, sampleAccount("second", 2))
	uris := []string{second, first}
	rows, err := s.Preview(uris)
	if err != nil || len(rows) != 2 || rows[0].Account != "fixture" {
		t.Fatal(rows, err)
	}
	if n, err := s.Import(uris, []Selection{{Index: 0}, {Index: 1}}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	entries, err := s.List(time.Unix(59, 0))
	if err != nil {
		t.Fatal(err)
	}
	matched := false
	for _, e := range entries {
		if e.Account == "fixture" {
			matched = e.Code == "4287082"
		}
	}
	if !matched {
		t.Fatal("seven-digit reference code mismatch")
	}
	for _, batch := range [][]string{{first}, {first, part(1, 2, 1, sampleAccount("mixed", 2))}} {
		if _, err := s.Preview(batch); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted missing or mixed-version parts")
		}
	}
}

func TestMalformedMigration(t *testing.T) {
	s, _, _ := testVault(t)
	good := sampleAccount("alice", 2)
	for _, tc := range []struct {
		name        string
		data        []byte
		unsupported bool
	}{
		{"oversized length", append([]byte{0x0a}, bytes.Repeat([]byte{0xff}, 10)...), false},
		{"truncated", []byte{0xa, 0x5, 0x8, 0x3}, false},
		{"bad number", []byte{0x0, 0x0}, false},
		{"bad known wire", []byte{0x8, 1}, false},
		{"unsupported group", []byte{0x33}, false},
		{"duplicate type", message(nil, 1, integer(good, 6, 2)), false},
		{"bad int32", integer(message(nil, 1, good), 5, 1<<40), false},
		{"missing multipart identity", integer(integer(message(nil, 1, good), 2, 1), 3, 2), false},
		{"future version", integer(message(nil, 1, good), 2, 3), false},
		{"HOTP", partData(3, 1, 0, good, sampleAccount("hotp", 1)), true},
		{"unknown type", partData(3, 1, 0, sampleAccount("unknown", 7)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := migrationURI(tc.data)
			n, err := s.Import([]string{uriA, u}, []Selection{{Index: 0}})
			if n != 0 || !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), u) || (tc.unsupported && !strings.Contains(err.Error(), "unsupported")) {
				t.Fatal(n, err)
			}
			if tc.name == "future version" && !strings.Contains(err.Error(), "迁移版本 3") {
				t.Fatal(err)
			}
		})
	}
	es, err := s.List(time.Now())
	if len(es) != 0 || err != nil {
		t.Fatal(es, err)
	}
}

func TestMigrationZeroCounter(t *testing.T) {
	// An export carries a separate issuer, so an unrelated colon in the
	// name is part of the account name and must survive migration.
	name := "region:alice"
	entries, err := parseBatch([]string{migrationURI(partData(1, 1, 0, sampleAccount(name, 2)))})
	if err != nil || len(entries) != 1 || entries[0].Account != name {
		t.Fatal(entries, err)
	}
	u := migrationURI(partData(1, 1, 0, integer(sampleAccount("alice", 2), 7, 0)))
	if _, err := parseBatch([]string{u}); err != nil {
		t.Fatal(err)
	}
}

func FuzzMigration(f *testing.F) {
	f.Add(partData(-11, 1, 0, sampleAccount("alice", 2)))
	f.Add([]byte{0x80})
	f.Add([]byte{0x0a, 0x80, 0x80})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			return
		}
		_, err := parseBatch([]string{migrationURI(data)})
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Fatal("unexpected error type")
		}
	})
}
