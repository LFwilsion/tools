// Package vault stores encrypted TOTP credentials and exposes their current codes.
package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var errStorage = errors.New("vault storage operation failed")
var errIntegrity = errors.New("vault authentication failed")

const checkText = "TOTP vault key check v1"

type Store struct {
	db   *sql.DB
	aead cipher.AEAD
	// The authenticated, randomly encrypted key check also identifies this vault.
	binding []byte
}

func Open(path string, key []byte) (*Store, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("invalid vault key length")
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, errors.New("vault encryption unavailable")
	}
	if path == "" {
		return nil, errors.New("missing vault path")
	}
	dsn := ":memory:?_txlock=immediate"
	if path != ":memory:" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, errStorage
		}
		f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, errStorage
		}
		if err = f.Close(); err != nil {
			return nil, errStorage
		}
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), RawQuery: "_busy_timeout=5000&_txlock=immediate"}
		dsn = u.String()
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, errStorage
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, aead: aead}
	if err = s.initialize(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) initialize() error {
	tx, err := s.db.Begin()
	if err != nil {
		return errStorage
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&count); err != nil {
		return errStorage
	}
	if count == 0 {
		if _, err = tx.Exec(`CREATE TABLE vault_meta (id INTEGER PRIMARY KEY CHECK(id=1), key_check BLOB NOT NULL);
			CREATE TABLE vault_entries (id INTEGER PRIMARY KEY AUTOINCREMENT, payload BLOB NOT NULL)`); err != nil {
			return errStorage
		}
		s.binding = s.aead.Seal(nil, nil, []byte(checkText), []byte("vault/key/v1"))
		if _, err = tx.Exec(`INSERT INTO vault_meta VALUES (1,?)`, s.binding); err != nil {
			return errStorage
		}
	} else {
		if err = tx.QueryRow(`SELECT key_check FROM vault_meta WHERE id=1`).Scan(&s.binding); err != nil {
			return errIntegrity
		}
		plain, err := s.aead.Open(nil, nil, s.binding, []byte("vault/key/v1"))
		if err != nil || !bytes.Equal(plain, []byte(checkText)) {
			return errIntegrity
		}
	}
	if _, err = tx.Exec(mnemonicSchema); err != nil {
		return errStorage
	}
	if err = tx.Commit(); err != nil {
		return errStorage
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) aad(id int64) []byte {
	aad := append([]byte("vault/entry/v1/"), s.binding...)
	return binary.BigEndian.AppendUint64(aad, uint64(id))
}

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

type stored struct {
	id int64
	c  credential
}

func (s *Store) decrypt(id int64, blob []byte) (credential, error) {
	plain, err := s.aead.Open(nil, nil, blob, s.aad(id))
	var c credential
	if err != nil || json.Unmarshal(plain, &c) != nil || c.validate() != nil {
		return credential{}, errIntegrity
	}
	return c, nil
}

type rowQueryer interface {
	QueryRow(string, ...any) *sql.Row
}

func (s *Store) credentialByID(q rowQueryer, id int64) (credential, error) {
	var blob []byte
	err := q.QueryRow(`SELECT payload FROM vault_entries WHERE id=?`, id).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return credential{}, ErrNotFound
	}
	if err != nil {
		return credential{}, errStorage
	}
	return s.decrypt(id, blob)
}

func (s *Store) records(q queryer) ([]stored, error) {
	rows, err := q.Query(`SELECT id,payload FROM vault_entries ORDER BY id`)
	if err != nil {
		return nil, errStorage
	}
	defer rows.Close()
	var list []stored
	for rows.Next() {
		var r stored
		var blob []byte
		if err = rows.Scan(&r.id, &blob); err != nil {
			return nil, errStorage
		}
		r.c, err = s.decrypt(r.id, blob)
		if err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	if rows.Err() != nil {
		return nil, errStorage
	}
	return list, nil
}

func (s *Store) List(now time.Time) ([]Entry, error) {
	if now.Unix() < 0 {
		return nil, invalid("time precedes TOTP epoch")
	}
	records, err := s.records(s.db)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(records))
	for _, r := range records {
		entries = append(entries, r.c.entry(r.id, now))
	}
	return entries, nil
}

func (s *Store) write(tx *sql.Tx, id int64, c credential) error {
	plain, err := json.Marshal(c)
	if err != nil {
		return errStorage
	}
	blob := s.aead.Seal(nil, nil, plain, s.aad(id))
	if _, err = tx.Exec(`UPDATE vault_entries SET payload=? WHERE id=?`, blob, id); err != nil {
		return errStorage
	}
	return nil
}

func (s *Store) insert(tx *sql.Tx, c credential) error {
	// Reserve the permanent ID inside this transaction so it can authenticate the ciphertext.
	result, err := tx.Exec(`INSERT INTO vault_entries (payload) VALUES (X'')`)
	if err != nil {
		return errStorage
	}
	id, err := result.LastInsertId()
	if err != nil {
		return errStorage
	}
	return s.write(tx, id, c)
}

func (s *Store) transaction(change func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return errStorage
	}
	defer tx.Rollback()
	if err = change(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return errStorage
	}
	return nil
}

func (s *Store) Add(in Input) error {
	c, err := parseInput(in)
	if err != nil {
		return err
	}
	return s.transaction(func(tx *sql.Tx) error {
		records, err := s.records(tx)
		if err != nil {
			return err
		}
		switch indexRecords(records).status(c) {
		case "duplicate":
			return ErrDuplicate
		case "conflict":
			return fmt.Errorf("%w: account conflict requires import confirmation", ErrDuplicate)
		}
		return s.insert(tx, c)
	})
}

type AccountPatch struct {
	Issuer  *string  `json:"issuer"`
	Account *string  `json:"account"`
	Secret  string   `json:"secret"`
	Origins []string `json:"origins"`
	Rules   []Rule   `json:"rules"`
}

func (s *Store) Update(id int64, issuer, account, secret string) error {
	return s.Patch(id, AccountPatch{Issuer: &issuer, Account: &account, Secret: secret})
}

func (s *Store) Patch(id int64, changes AccountPatch) error {
	if changes.Origins != nil && changes.Rules != nil {
		return invalid("provide rules or legacy origins, not both")
	}
	if changes.Issuer == nil && changes.Account == nil && changes.Secret == "" && changes.Origins == nil && changes.Rules == nil {
		return invalid("no account changes supplied")
	}
	return s.transaction(func(tx *sql.Tx) error {
		records, err := s.records(tx)
		if err != nil {
			return err
		}
		for _, r := range records {
			if r.id != id {
				continue
			}
			previousLabel := labelOf(r.c)
			if changes.Secret != "" {
				r.c.Seed, err = decodeSeed(changes.Secret)
				if err != nil {
					return err
				}
			}
			if changes.Issuer != nil {
				r.c.Issuer = *changes.Issuer
			}
			if changes.Account != nil {
				r.c.Account = *changes.Account
			}
			if changes.Origins != nil {
				for _, rule := range r.c.Rules {
					if rule.Mode != "site" {
						return invalid("scoped bindings require the rules field")
					}
				}
				r.c.Origins = changes.Origins
				r.c.Rules = nil
			}
			if changes.Rules != nil {
				r.c.Origins = nil
				r.c.Rules = changes.Rules
			}
			if err = r.c.validate(); err != nil {
				return err
			}
			for _, other := range records {
				if other.id == id || labelOf(other.c) != labelOf(r.c) {
					continue
				}
				if labelOf(r.c) != previousLabel || paramsOf(other.c) == paramsOf(r.c) {
					return ErrDuplicate
				}
			}
			return s.write(tx, id, r.c)
		}
		return ErrNotFound
	})
}

func (s *Store) Delete(id int64) error {
	res, err := s.db.Exec(`DELETE FROM vault_entries WHERE id=?`, id)
	if err != nil {
		return errStorage
	}
	count, err := res.RowsAffected()
	if err != nil {
		return errStorage
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}
