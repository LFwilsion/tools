package vault

import (
	"crypto/sha256"
	"database/sql"
	"net/url"
	"strings"
)

type label struct{ issuer, account string }
type parameters struct {
	seed           [32]byte
	algorithm      string
	digits, period int
}
type credentialIndex map[label]map[parameters]bool

func labelOf(c credential) label { return label{strings.ToLower(c.Issuer), strings.ToLower(c.Account)} }
func paramsOf(c credential) parameters {
	return parameters{sha256.Sum256(c.Seed), c.Algorithm, c.Digits, c.Period}
}
func (index credentialIndex) remember(c credential) {
	l := labelOf(c)
	if index[l] == nil {
		index[l] = make(map[parameters]bool)
	}
	index[l][paramsOf(c)] = true
}
func (index credentialIndex) status(c credential) string {
	known := index[labelOf(c)]
	if known[paramsOf(c)] {
		return "duplicate"
	}
	if len(known) > 0 {
		return "conflict"
	}
	return "new"
}
func indexRecords(records []stored) credentialIndex {
	index := make(credentialIndex)
	for _, r := range records {
		index.remember(r.c)
	}
	return index
}

func (s *Store) Preview(uris []string) ([]Candidate, error) {
	credentials, err := parseBatch(uris)
	if err != nil {
		return nil, err
	}
	records, err := s.records(s.db)
	if err != nil {
		return nil, err
	}
	index := indexRecords(records)
	items := make([]Candidate, 0, len(credentials))
	for i, c := range credentials {
		items = append(items, Candidate{Index: i, Issuer: c.Issuer, Account: c.Account, Status: index.status(c)})
		index.remember(c)
	}
	return items, nil
}

func (s *Store) Import(uris []string, selections []Selection) (int, error) {
	credentials, err := parseBatch(uris)
	if err != nil {
		return 0, err
	}
	selected := make(map[int]bool)
	for _, sel := range selections {
		if sel.Index < 0 || sel.Index >= len(credentials) {
			return 0, invalid("selection index out of range")
		}
		if _, seen := selected[sel.Index]; seen {
			return 0, invalid("repeated selection index")
		}
		selected[sel.Index] = sel.AllowConflict
	}
	count := 0
	err = s.transaction(func(tx *sql.Tx) error {
		records, err := s.records(tx)
		if err != nil {
			return err
		}
		index := indexRecords(records)
		for i, c := range credentials {
			confirmed, ok := selected[i]
			if !ok {
				continue
			}
			switch index.status(c) {
			case "duplicate":
				continue
			case "conflict":
				if !confirmed {
					return invalid("account conflict requires confirmation")
				}
			}
			if err = s.insert(tx, c); err != nil {
				return err
			}
			index.remember(c)
			count++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

const maxItems = 4096

type migrationGroup struct {
	version uint64
	size    int
	parts   map[int][]credential
}
type batchItem struct {
	entries []credential
	group   *migrationGroup
}

func parseBatch(uris []string) ([]credential, error) {
	if len(uris) == 0 || len(uris) > maxItems {
		return nil, invalid("invalid number of input URIs")
	}
	var items []batchItem
	groups := make(map[int32]*migrationGroup)
	totalBytes, totalEntries := 0, 0
	for _, raw := range uris {
		totalBytes += len(raw)
		if len(raw) > 1<<20 || totalBytes > 8<<20 {
			return nil, invalid("import exceeds size limit")
		}
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.User != nil || u.Fragment != "" {
			return nil, invalid("malformed OTP URI")
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, invalid("malformed URI query")
		}
		for _, values := range q {
			if len(values) != 1 {
				return nil, invalid("ambiguous URI parameter")
			}
		}
		switch u.Scheme {
		case "otpauth":
			c, err := parseOTP(u, q)
			if err != nil {
				return nil, err
			}
			items = append(items, batchItem{entries: []credential{c}})
			totalEntries++
		case "otpauth-migration":
			if !strings.EqualFold(u.Host, "offline") || (u.Path != "" && u.Path != "/") {
				return nil, invalid("unsupported migration URI")
			}
			part, err := decodeMigration(q.Get("data"))
			if err != nil {
				return nil, err
			}
			totalEntries += len(part.entries)
			if !part.hasID {
				items = append(items, batchItem{entries: part.entries})
				break
			}
			group := groups[part.id]
			if group == nil {
				group = &migrationGroup{version: part.version, size: part.size, parts: make(map[int][]credential)}
				groups[part.id] = group
				items = append(items, batchItem{group: group})
			}
			if group.version != part.version || group.size != part.size || group.parts[part.index] != nil {
				return nil, invalid("inconsistent or repeated migration batch part")
			}
			group.parts[part.index] = part.entries
		default:
			return nil, invalid("unsupported OTP URI scheme")
		}
		if totalEntries > maxItems {
			return nil, invalid("too many import entries")
		}
	}
	result := make([]credential, 0, totalEntries)
	for _, item := range items {
		if item.group == nil {
			result = append(result, item.entries...)
			continue
		}
		g := item.group
		if len(g.parts) != g.size {
			return nil, invalid("incomplete migration batch")
		}
		for i := 0; i < g.size; i++ {
			result = append(result, g.parts[i]...)
		}
	}
	return result, nil
}
