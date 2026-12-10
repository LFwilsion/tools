package vault

import (
	"bytes"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const MaxBackupBytes = 1 << 20
const backupFormat = "tools-totp-backup"
const backupVersion = 1

var backupBase32 = base32.StdEncoding.WithPadding(base32.NoPadding)

type backupFile struct {
	Format   string          `json:"format"`
	Version  int             `json:"version"`
	Accounts []backupAccount `json:"accounts"`
}

type backupAccount struct {
	Issuer    string `json:"issuer"`
	Account   string `json:"account"`
	Secret    string `json:"secret"`
	Algorithm string `json:"algorithm"`
	Digits    int    `json:"digits"`
	Period    int    `json:"period"`
	Rules     []Rule `json:"rules"`
}

func (s *Store) ExportBackup(ids []int64) (json.RawMessage, error) {
	var out bytes.Buffer
	// Limit serialized data while reading the consistent snapshot, not after
	// collecting every decrypted account from an arbitrarily large selection.
	fmt.Fprintf(&out, `{"format":%q,"version":%d,"accounts":[`, backupFormat, backupVersion)
	first := true
	err := s.visitExportEntries(ids, func(c credential) error {
		rules, err := normalizeRules(c.bindingRules())
		if err != nil {
			return err
		}
		item, err := json.Marshal(backupAccount{c.Issuer, c.Account, backupBase32.EncodeToString(c.Seed), c.Algorithm, c.Digits, c.Period, rules})
		if err != nil {
			return errStorage
		}
		if out.Len()+len(item)+3 > MaxBackupBytes { // optional comma plus closing ]}
			return invalid("备份过大，请分批导出")
		}
		if !first {
			out.WriteByte(',')
		}
		first = false
		out.Write(item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.WriteString(`]}`)
	return out.Bytes(), nil
}

func (s *Store) PreviewBackup(raw string) ([]Candidate, error) {
	entries, err := decodeBackup(raw)
	if err != nil {
		return nil, err
	}
	return s.previewCredentials(entries, true)
}

func (s *Store) ImportBackup(raw string, selections []Selection) (ImportResult, error) {
	entries, err := decodeBackup(raw)
	if err != nil {
		return ImportResult{}, err
	}
	return s.importCredentials(entries, selections, true)
}

func decodeBackup(raw string) ([]credential, error) {
	bad := invalid("备份文件无效或版本不受支持")
	if len(raw) > MaxBackupBytes || !utf8.ValidString(raw) {
		return nil, bad
	}
	// Go's struct decoder normally accepts duplicate keys with last-value-wins semantics.
	if !uniqueBackupKeys(json.NewDecoder(strings.NewReader(raw)), 0) {
		return nil, bad
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	var file backupFile
	if d.Decode(&file) != nil || d.Decode(new(any)) != io.EOF || file.Format != backupFormat || file.Version != backupVersion || len(file.Accounts) == 0 || len(file.Accounts) > maxItems {
		return nil, bad
	}
	entries := make([]credential, 0, len(file.Accounts))
	for _, item := range file.Accounts {
		if len(item.Secret) > backupBase32.EncodedLen(4096) || item.Rules == nil {
			return nil, bad
		}
		seed, err := backupBase32.DecodeString(item.Secret)
		if err != nil || item.Secret != backupBase32.EncodeToString(seed) {
			return nil, bad
		}
		c := credential{Issuer: item.Issuer, Account: item.Account, Seed: seed, Algorithm: item.Algorithm, Digits: item.Digits, Period: item.Period, Rules: item.Rules}
		if c.validate() != nil {
			return nil, bad
		}
		entries = append(entries, c)
	}
	return entries, nil
}

func uniqueBackupKeys(d *json.Decoder, depth int) bool {
	if depth > 5 {
		return false
	}
	t, err := d.Token()
	if err != nil {
		return false
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			s, ok := key.(string)
			s = strings.ToLower(s)
			if err != nil || !ok || seen[s] || !uniqueBackupKeys(d, depth+1) {
				return false
			}
			seen[s] = true
		}
		close, err := d.Token()
		return err == nil && close == json.Delim('}')
	case json.Delim('['):
		for d.More() {
			if !uniqueBackupKeys(d, depth+1) {
				return false
			}
		}
		close, err := d.Token()
		return err == nil && close == json.Delim(']')
	default:
		return true
	}
}

type credentialKey struct {
	label
	parameters
}

func keyOf(c credential) credentialKey { return credentialKey{labelOf(c), paramsOf(c)} }

func exactRecords(records []stored) map[credentialKey]stored {
	local := make(map[credentialKey]stored, len(records))
	for _, r := range records {
		local[keyOf(r.c)] = r
	}
	return local
}

func appendRules(current, incoming credential) ([]Rule, bool, error) {
	rules := append([]Rule(nil), current.bindingRules()...)
	seen := make(map[Rule]bool, len(rules))
	for _, rule := range rules {
		seen[rule] = true
	}
	initial := len(rules)
	for _, rule := range incoming.bindingRules() {
		if !seen[rule] {
			rules = append(rules, rule)
			seen[rule] = true
		}
	}
	if len(rules) == initial {
		return nil, false, nil
	}
	validated, err := normalizeRules(rules)
	return validated, true, err
}
