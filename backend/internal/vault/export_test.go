package vault

import (
	"bytes"
	"encoding/base32"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestExportRoundTrip(t *testing.T) {
	source, _, _ := testVault(t)
	var ids []int64
	for i := range 48 {
		issuer := []string{"Corp:分部 / 100%", "", "R&D + ?#"}[i%3]
		account := fmt.Sprintf("%s:用户/%02d+&?#%%", issuer, i)
		seed := base32.StdEncoding.EncodeToString([]byte(fmt.Sprintf("synthetic export fixture %d", i)))
		uri := fmt.Sprintf("otpauth://totp/fixture?secret=%s&algorithm=%s&digits=%d", seed, []string{"SHA1", "SHA256", "SHA512"}[i%3], 6+i%3)
		if err := source.Add(Input{URI: uri, Issuer: &issuer, Account: &account, Origins: []string{"https://fixture.invalid"}}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, int64(i+1))
	}
	slices.Reverse(ids)
	original, err := source.records(source.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"standard", "migration"} {
		t.Run(format, func(t *testing.T) {
			pages, err := source.Export(ids, format)
			if err != nil {
				t.Fatal(err)
			}
			if format == "migration" && (len(pages) < 2 || len(pages) >= len(ids)) {
				t.Fatal("expected packed multipart export", len(pages))
			}
			if format == "standard" && len(pages) != len(ids) {
				t.Fatal("expected one URI per account")
			}
			var uris []string
			var id int32
			for i, page := range pages {
				if page.Label == "" || len(page.URI) > 2331 {
					t.Fatal("invalid QR page", i)
				}
				u, err := url.Parse(page.URI)
				if err != nil {
					t.Fatal("invalid URI")
				}
				if format == "migration" {
					part, err := decodeMigration(u.Query().Get("data"))
					if err != nil {
						t.Fatal(err)
					}
					if i == 0 {
						id = part.id
					}
					if !part.hasID || part.id == 0 || id != part.id || part.version != 1 || part.index != i || part.size != len(pages) {
						t.Fatal("invalid batch metadata", i)
					}
				} else if u.Scheme != "otpauth" || u.Host != "totp" || strings.Contains(u.Query().Get("secret"), "=") {
					t.Fatal("invalid key URI", i)
				}
				uris = append(uris, page.URI)
			}
			if format == "migration" {
				slices.Reverse(uris)
			}
			dest, _, _ := testVault(t)
			candidates, err := dest.Preview(uris)
			if err != nil || len(candidates) != len(ids) {
				t.Fatal("preview", err)
			}
			var selected []Selection
			for i := range candidates {
				selected = append(selected, Selection{Index: i})
			}
			n, err := dest.Import(uris, selected)
			if err != nil || n != len(ids) {
				t.Fatal("import", n, err)
			}
			rows, err := dest.records(dest.db)
			if err != nil {
				t.Fatal(err)
			}
			for i, row := range rows {
				want := original[ids[i]-1].c
				got := row.c
				if got.Issuer != want.Issuer || got.Account != want.Account || !bytes.Equal(got.Seed, want.Seed) || got.Algorithm != want.Algorithm || got.Digits != want.Digits || got.Period != want.Period || len(got.Origins) != 0 {
					t.Fatal("credential changed", i)
				}
			}
		})
	}
}

func TestExportSelectionAndFailures(t *testing.T) {
	s, _, _ := testVault(t)
	for _, uri := range []string{uriA, strings.Replace(uriB, "alice", "bob", 1) + "&period=60", strings.Replace(uriB, "alice", "bad", 1)} {
		if err := s.Add(Input{URI: uri}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`UPDATE vault_entries SET payload=(SELECT payload FROM vault_entries WHERE id=1) WHERE id=3`); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"standard", "migration"} {
		if pages, err := s.Export([]int64{1}, format); err != nil || len(pages) != 1 {
			t.Fatal("unselected damaged record blocked export", err)
		}
		for _, tc := range []struct {
			ids  []int64
			want error
		}{{nil, ErrInvalid}, {[]int64{1, 0}, ErrInvalid}, {[]int64{1, 1}, ErrInvalid}, {[]int64{1, 4}, ErrNotFound}, {[]int64{1, 3}, errIntegrity}} {
			if pages, err := s.Export(tc.ids, format); len(pages) != 0 || !errors.Is(err, tc.want) {
				t.Fatal("partial or incorrect result", tc.ids, err)
			}
		}
	}
	if p, err := s.Export([]int64{1}, "unknown"); len(p) != 0 || !errors.Is(err, ErrInvalid) {
		t.Fatal("bad format", err)
	}
	if p, err := s.Export([]int64{1, 2}, "migration"); len(p) != 0 || !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "standard") {
		t.Fatal("unsupported period", err)
	}
	p, err := s.Export([]int64{2}, "standard")
	if err != nil || len(p) != 1 {
		t.Fatal(err)
	}
	restored, err := parseBatch([]string{p[0].URI})
	if err != nil || restored[0].Period != 60 {
		t.Fatal("lost period", err)
	}
}

func TestExportOversizedAccount(t *testing.T) {
	s, _, _ := testVault(t)
	if err := s.Add(Input{URI: uriA}); err != nil {
		t.Fatal(err)
	}
	account := strings.Repeat("界", 1300)
	if err := s.Add(Input{URI: uriB, Account: &account}); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"standard", "migration"} {
		if pages, err := s.Export([]int64{1, 2}, format); len(pages) != 0 || !errors.Is(err, ErrInvalid) {
			t.Fatal("oversize page", format, err)
		}
	}
}
