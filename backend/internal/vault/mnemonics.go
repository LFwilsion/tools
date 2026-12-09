package vault

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
)

const mnemonicSchema = `
CREATE TABLE IF NOT EXISTS mnemonic_config (
 id INTEGER PRIMARY KEY CHECK (id = 1), salt TEXT NOT NULL, iv TEXT NOT NULL, ciphertext TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS mnemonic_pin_config (
 id INTEGER PRIMARY KEY CHECK (id = 1), salt TEXT NOT NULL, iv TEXT NOT NULL, ciphertext TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS mnemonic_entries (
 id TEXT PRIMARY KEY NOT NULL, platform TEXT NOT NULL, account TEXT NOT NULL,
 count INTEGER NOT NULL CHECK (count BETWEEN 1 AND 128), iv TEXT NOT NULL, ciphertext TEXT NOT NULL
);`

// A PIN envelope takes precedence over the original offline recovery record.
const activeMnemonicConfig = `SELECT 'pin' AS mode,salt,iv,ciphertext FROM mnemonic_pin_config
	UNION ALL SELECT '',salt,iv,ciphertext FROM mnemonic_config
	WHERE NOT EXISTS (SELECT 1 FROM mnemonic_pin_config)`

var mnemonicID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var ErrMnemonicNeedsSetup = errors.New("mnemonic configuration required")

type MnemonicEnvelope struct {
	IV         string `json:"iv"`
	Ciphertext string `json:"ciphertext"`
}

type MnemonicConfig struct {
	Mode string `json:"mode,omitempty"`
	Salt string `json:"salt"`
	MnemonicEnvelope
}

type MnemonicSummary struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Account  string `json:"account"`
	Count    int    `json:"count"`
}

type MnemonicInput struct {
	MnemonicSummary
	MnemonicEnvelope
}

type MnemonicList struct {
	Config  *MnemonicConfig   `json:"config"`
	Entries []MnemonicSummary `json:"entries"`
}

func validBase64Size(value string, min, max int) bool {
	if len(value) < base64.StdEncoding.EncodedLen(min) || len(value) > base64.StdEncoding.EncodedLen(max) || strings.ContainsAny(value, "\r\n") {
		return false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) >= min && len(decoded) <= max
}

func mnemonicInserted(result sql.Result, err error) error {
	if err != nil {
		return errStorage
	}
	n, err := result.RowsAffected()
	if err != nil {
		return errStorage
	}
	if n == 0 {
		return ErrDuplicate
	}
	return nil
}

func (in MnemonicConfig) validPIN() bool {
	const wrappedKeySize = 32 + 16 // AES-256 entry key and GCM authentication tag
	return in.Mode == "pin" && validBase64Size(in.Salt, 16, 16) && validBase64Size(in.IV, 12, 12) && validBase64Size(in.Ciphertext, wrappedKeySize, wrappedKeySize)
}

func (s *Store) SetupMnemonics(in MnemonicConfig) error {
	if !in.validPIN() {
		return ErrInvalid
	}
	return mnemonicInserted(s.db.Exec(`INSERT INTO mnemonic_pin_config (id,salt,iv,ciphertext)
		SELECT 1,?,?,? WHERE NOT EXISTS (SELECT 1 FROM mnemonic_config)
		ON CONFLICT(id) DO NOTHING`, in.Salt, in.IV, in.Ciphertext))
}

func (s *Store) MigrateMnemonicPIN(previousSalt string, in MnemonicConfig) error {
	if !in.validPIN() || !validBase64Size(previousSalt, 16, 16) {
		return ErrInvalid
	}
	return mnemonicInserted(s.db.Exec(`INSERT INTO mnemonic_pin_config (id,salt,iv,ciphertext)
		SELECT id,?,?,? FROM mnemonic_config WHERE id=1 AND salt=?
		ON CONFLICT(id) DO NOTHING`, in.Salt, in.IV, in.Ciphertext, previousSalt))
}

func (s *Store) AddMnemonic(in MnemonicInput) error {
	// The browser checks individual UTF-8 word lengths before encryption. Only the envelope is visible here.
	if !mnemonicID.MatchString(in.ID) || strings.TrimSpace(in.Platform) == "" || strings.TrimSpace(in.Account) == "" || in.Count < 1 || in.Count > 128 || !validBase64Size(in.IV, 12, 12) || !validBase64Size(in.Ciphertext, 17, 256<<10) {
		return ErrInvalid
	}
	return s.transaction(func(tx *sql.Tx) error {
		var configured bool
		if err := tx.QueryRow(`SELECT EXISTS(` + activeMnemonicConfig + `)`).Scan(&configured); err != nil {
			return errStorage
		}
		if !configured {
			return ErrMnemonicNeedsSetup
		}
		return mnemonicInserted(tx.Exec(`INSERT INTO mnemonic_entries (id,platform,account,count,iv,ciphertext) VALUES (?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, in.ID, in.Platform, in.Account, in.Count, in.IV, in.Ciphertext))
	})
}

func (s *Store) ListMnemonics() (MnemonicList, error) {
	list := MnemonicList{Entries: []MnemonicSummary{}}
	var c MnemonicConfig
	err := s.db.QueryRow(activeMnemonicConfig).Scan(&c.Mode, &c.Salt, &c.IV, &c.Ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return list, nil
	}
	if err != nil {
		return MnemonicList{}, errStorage
	}
	list.Config = &c
	rows, err := s.db.Query(`SELECT id,platform,account,count FROM mnemonic_entries ORDER BY rowid`)
	if err != nil {
		return MnemonicList{}, errStorage
	}
	defer rows.Close()
	for rows.Next() {
		var row MnemonicSummary
		if err := rows.Scan(&row.ID, &row.Platform, &row.Account, &row.Count); err != nil {
			return MnemonicList{}, errStorage
		}
		list.Entries = append(list.Entries, row)
	}
	if rows.Err() != nil {
		return MnemonicList{}, errStorage
	}
	return list, nil
}

// DeleteMnemonics removes whole envelopes, including any encrypted source image.
// A missing ID rolls back the entire batch; configuration is never changed.
func (s *Store) DeleteMnemonics(ids []string) error {
	if len(ids) == 0 || len(ids) > 128 {
		return ErrInvalid
	}
	unique := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !mnemonicID.MatchString(id) {
			return ErrInvalid
		}
		unique[id] = struct{}{}
	}
	return s.transaction(func(tx *sql.Tx) error {
		for id := range unique {
			result, err := tx.Exec(`DELETE FROM mnemonic_entries WHERE id=?`, id)
			if err != nil {
				return errStorage
			}
			n, err := result.RowsAffected()
			if err != nil {
				return errStorage
			}
			if n != 1 {
				return ErrNotFound
			}
		}
		return nil
	})
}

func (s *Store) GetMnemonic(id string) (MnemonicEnvelope, error) {
	if !mnemonicID.MatchString(id) {
		return MnemonicEnvelope{}, ErrInvalid
	}
	var e MnemonicEnvelope
	err := s.db.QueryRow(`SELECT iv,ciphertext FROM mnemonic_entries WHERE id=?`, id).Scan(&e.IV, &e.Ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return MnemonicEnvelope{}, ErrNotFound
	}
	if err != nil {
		return MnemonicEnvelope{}, errStorage
	}
	return e, nil
}
