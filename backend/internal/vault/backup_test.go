package vault

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestToolsBackupValidation(t *testing.T) {
	const valid = `{"format":"tools-totp-backup","version":1,"accounts":[{"issuer":"","account":"Synthetic","secret":"MY","algorithm":"SHA512","digits":8,"period":42,"rules":[{"url":"https://backup.example/#/login","mode":"exact"}]}]}`
	if _, err := decodeBackup(valid); err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string]string{
		"extra document":        valid + `{}`,
		"unknown key":           strings.Replace(valid, `"version":1`, `"version":1,"extra":false`, 1),
		"duplicate key":         strings.Replace(valid, `"version":1`, `"version":2,"version":1`, 1),
		"ambiguous key":         strings.Replace(valid, `"mode":"exact"`, `"Mode":"site","mode":"exact"`, 1),
		"unknown version":       strings.Replace(valid, `"version":1`, `"version":2`, 1),
		"noncanonical seed":     strings.Replace(valid, `"MY"`, `"my"`, 1),
		"unsupported algorithm": strings.Replace(valid, `"SHA512"`, `"MD5"`, 1),
		"unknown binding scope": strings.Replace(valid, `"exact"`, `"path"`, 1),
		"invalid escaped route": strings.Replace(valid, `#/login`, `#/lo%2Fgin`, 1),
		"route query":           strings.Replace(valid, `#/login`, `#/login?token=private`, 1),
		"too large":             valid + strings.Repeat(" ", MaxBackupBytes),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeBackup(input); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "private") {
				t.Fatal("invalid file accepted or sensitive data disclosed")
			}
		})
	}
}

func TestToolsBackupConflictRollsBackChanges(t *testing.T) {
	s, _, _ := testVault(t)
	account := "held"
	if err := s.Add(Input{Account: &account, Secret: "MY", Origins: []string{"https://local.example"}}); err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(backupFile{Format: backupFormat, Version: backupVersion, Accounts: []backupAccount{
		{Account: "held", Secret: "MY", Algorithm: "SHA1", Period: 30, Digits: 6, Rules: []Rule{{URL: "https://backup.example/#/login", Mode: ruleExact}}},
		{Account: "new", Secret: "MY", Algorithm: "SHA1", Period: 30, Digits: 6, Rules: []Rule{}},
		{Account: "held", Secret: "MZXQ", Algorithm: "SHA1", Period: 30, Digits: 6, Rules: []Rule{}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	selections := []Selection{{Index: 0, MergeRules: true}, {Index: 1}, {Index: 2}}
	if result, err := s.ImportBackup(string(file), selections); !errors.Is(err, ErrInvalid) || result != (ImportResult{}) {
		t.Fatal("unconfirmed conflict did not block import", err)
	}
	rows, err := s.List(time.Unix(59, 0))
	if err != nil || len(rows) != 1 || len(rows[0].Rules) != 1 || rows[0].Rules[0] != (Rule{URL: "https://local.example", Mode: ruleSite}) {
		t.Fatal("failed import partially mutated the vault", err)
	}
	selections[2].AllowConflict = true
	if result, err := s.ImportBackup(string(file), selections); err != nil || result != (ImportResult{Imported: 2, Merged: 1}) {
		t.Fatal("confirmed conflict did not import independently", result, err)
	}
}
