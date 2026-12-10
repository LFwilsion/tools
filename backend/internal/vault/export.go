package vault

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/big"
	"net/url"
	"strconv"
	"strings"
)

// A version 40 QR at medium error correction holds 2331 byte-mode characters.
const maxQRBytes = 2331

type ExportPage struct {
	URI   string `json:"uri"`
	Label string `json:"label"`
}

func (s *Store) Export(ids []int64, format string) ([]ExportPage, error) {
	if format != "standard" && format != "migration" {
		return nil, invalid("请选择 standard 或 migration 导出格式")
	}
	entries, err := s.exportEntries(ids)
	if err != nil {
		return nil, err
	}
	if format == "migration" {
		return migrationPages(entries)
	}
	return standardPages(entries)
}

func (s *Store) visitExportEntries(ids []int64, visit func(credential) error) error {
	if len(ids) == 0 || len(ids) > maxItems {
		return invalid("导出条目数量无效")
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return invalid("导出条目编号无效或重复")
		}
		seen[id] = true
	}
	return s.transaction(func(tx *sql.Tx) error {
		for _, id := range ids {
			c, err := s.credentialByID(tx, id)
			if err != nil {
				return err
			}
			if err := visit(c); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) exportEntries(ids []int64) ([]credential, error) {
	var entries []credential
	err := s.visitExportEntries(ids, func(c credential) error {
		entries = append(entries, c)
		return nil
	})
	return entries, err
}

func standardPages(entries []credential) ([]ExportPage, error) {
	pages := make([]ExportPage, 0, len(entries))
	for _, c := range entries {
		query := url.Values{
			"secret":    {base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(c.Seed)},
			"algorithm": {c.Algorithm},
			"digits":    {strconv.Itoa(c.Digits)},
			"period":    {strconv.Itoa(c.Period)},
		}
		if c.Issuer != "" {
			query.Set("issuer", c.Issuer)
		}
		path := escapeLabelPart(c.Account)
		if c.Issuer != "" || strings.Contains(c.Account, ":") {
			path = escapeLabelPart(c.Issuer) + ":" + path
		}
		uri := "otpauth://totp/" + path + "?" + strings.ReplaceAll(query.Encode(), "+", "%20")
		if len(uri) > maxQRBytes {
			return nil, invalid("条目过大，无法生成标准二维码")
		}
		label := c.Account
		if c.Issuer != "" {
			label = c.Issuer + ":" + c.Account
		}
		pages = append(pages, ExportPage{URI: uri, Label: label})
	}
	return pages, nil
}

func escapeLabelPart(s string) string { return strings.ReplaceAll(url.PathEscape(s), ":", "%3A") }

func appendInteger(dst []byte, field, value uint64) []byte {
	dst = binary.AppendUvarint(dst, field<<3)
	return binary.AppendUvarint(dst, value)
}

func appendMessage(dst []byte, field uint64, value []byte) []byte {
	dst = binary.AppendUvarint(dst, field<<3|2)
	dst = binary.AppendUvarint(dst, uint64(len(value)))
	return append(dst, value...)
}

func encodeParameters(c credential) []byte {
	name := c.Account
	// Some importers interpret a colon in the name as an issuer prefix.
	if strings.Contains(name, ":") {
		name = c.Issuer + ":" + name
	}
	p := appendMessage(nil, 1, c.Seed)
	p = appendMessage(p, 2, []byte(name))
	if c.Issuer != "" {
		p = appendMessage(p, 3, []byte(c.Issuer))
	}
	algorithm := map[string]uint64{"SHA1": 1, "SHA256": 2, "SHA512": 3}[c.Algorithm]
	digits := map[int]uint64{6: 1, 8: 2, 7: 3}[c.Digits]
	p = appendInteger(p, 4, algorithm)
	p = appendInteger(p, 5, digits)
	return appendInteger(p, 6, 2) // TOTP
}

func encodeMigrationURI(data []byte) string {
	return "otpauth-migration://offline?data=" + url.QueryEscape(base64.StdEncoding.EncodeToString(data))
}

func migrationPages(entries []credential) ([]ExportPage, error) {
	// Keep packed pages comfortably scannable. An unusually large single entry
	// may use the full QR capacity, checked after adding the batch metadata.
	const targetBytes = 1200
	var groups [][]byte
	var group []byte
	for _, c := range entries {
		if c.Period != 30 {
			return nil, invalid("迁移二维码仅支持 30 秒周期，请使用标准格式（standard）导出")
		}
		param := encodeParameters(c)
		next := appendMessage(group, 1, param)
		if len(group) > 0 && len(encodeMigrationURI(next)) > targetBytes {
			groups = append(groups, group)
			next = appendMessage(nil, 1, param)
		}
		group = next
	}
	groups = append(groups, group)
	random, err := rand.Int(rand.Reader, big.NewInt(1<<31-1))
	if err != nil {
		return nil, errStorage
	}
	batchID := random.Uint64() + 1
	pages := make([]ExportPage, 0, len(groups))
	for i, data := range groups {
		data = appendInteger(data, 2, 1) // version
		data = appendInteger(data, 3, uint64(len(groups)))
		data = appendInteger(data, 4, uint64(i))
		data = appendInteger(data, 5, batchID)
		uri := encodeMigrationURI(data)
		if len(uri) > maxQRBytes {
			return nil, invalid("条目过大，无法生成迁移二维码，请尝试标准格式（standard）导出")
		}
		pages = append(pages, ExportPage{URI: uri, Label: fmt.Sprintf("迁移二维码 %d/%d", i+1, len(groups))})
	}
	return pages, nil
}
