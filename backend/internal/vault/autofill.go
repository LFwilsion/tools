package vault

import (
	"net/netip"
	"net/url"

	"strconv"
	"strings"
	"time"
)

// normalizeOrigin accepts a serialized web origin, optionally followed by '/'.
func normalizeOrigin(raw string) (string, error) {
	bad := invalid("invalid autofill origin")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || strings.ContainsAny(raw, `?#%*\`) || (u.Path != "" && u.Path != "/") {
		return "", bad
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(u.Host, ":") {
		return "", bad
	}
	if strings.HasPrefix(u.Host, "[") {
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.Is6() {
			return "", bad
		}
		if u.Scheme == "http" && host != "::1" {
			return "", bad
		}
		host = "[" + addr.String() + "]"
	} else {
		// Browser-serialized DNS names (including IDNs) use ASCII.
		for _, c := range host {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return "", bad
			}
		}
	}
	ip, _ := netip.ParseAddr(host)
	loopback := host == "localhost" || host == "[::1]" || (ip.Is4() && ip.IsLoopback())
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return "", bad
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return "", bad
		}
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			host += ":" + strconv.FormatUint(n, 10)
		}
	}
	return u.Scheme + "://" + host, nil
}

func normalizeOrigins(values []string) ([]string, error) {
	origins := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		origin, err := normalizeOrigin(value)
		if err != nil {
			return nil, err
		}
		if !seen[origin] {
			origins = append(origins, origin)
			seen[origin] = true
		}
	}
	return origins, nil
}

type AutofillAccount struct {
	ID      int64  `json:"id"`
	Issuer  string `json:"issuer"`
	Account string `json:"account"`
}

func (s *Store) AutofillAccounts(rawOrigin string) ([]AutofillAccount, error) {
	origin, err := normalizeOrigin(rawOrigin)
	if err != nil {
		return nil, err
	}
	return s.matchAccounts(pageURL{origin: origin}, true)
}

func (s *Store) AutofillPageAccounts(rawPage string) ([]AutofillAccount, error) {
	page, err := parsePage(rawPage)
	if err != nil {
		return nil, err
	}
	return s.matchAccounts(page, false)
}

func (s *Store) matchAccounts(page pageURL, legacy bool) ([]AutofillAccount, error) {
	records, err := s.autofillRecords(page, legacy)
	if err != nil {
		return nil, err
	}
	matches := make([]AutofillAccount, 0, len(records))
	for _, r := range records {
		matches = append(matches, AutofillAccount{ID: r.id, Issuer: r.c.Issuer, Account: r.c.Account})
	}
	return matches, nil
}

func (s *Store) autofillRecords(page pageURL, legacy bool) ([]stored, error) {
	records, err := s.records(s.db)
	if err != nil {
		return nil, err
	}
	var matches []stored
	best := 0
	for _, r := range records {
		priority := 0
		for _, rule := range r.c.bindingRules() {
			if legacy && rule.Mode != ruleSite {
				target, err := parsePage(rule.URL)
				if err == nil && target.origin == page.origin {
					// The caller cannot attest a page, so never fall back on this origin.
					return nil, nil
				}
				continue
			}
			priority = max(priority, rulePriority(rule, page))
		}
		if priority > best {
			best, matches = priority, matches[:0]
		}
		if priority > 0 && priority == best {
			matches = append(matches, r)
		}
	}
	return matches, nil
}

type AutofillCode struct {
	Code       string `json:"code"`
	ExpiresAt  int64  `json:"expiresAt"`
	ServerTime int64  `json:"serverTime"`
}

func (s *Store) AutofillCode(id int64, rawOrigin string, now time.Time) (AutofillCode, error) {
	origin, err := normalizeOrigin(rawOrigin)
	if err != nil {
		return AutofillCode{}, err
	}
	return s.autofillCode(id, pageURL{origin: origin}, true, now)
}

func (s *Store) AutofillPageCode(id int64, rawPage string, now time.Time) (AutofillCode, error) {
	page, err := parsePage(rawPage)
	if err != nil {
		return AutofillCode{}, err
	}
	return s.autofillCode(id, page, false, now)
}

func (s *Store) autofillCode(id int64, page pageURL, legacy bool, now time.Time) (AutofillCode, error) {
	if id < 1 || now.Unix() < 0 {
		return AutofillCode{}, invalid("invalid account ID or time")
	}
	rows, err := s.autofillRecords(page, legacy)
	if err != nil {
		return AutofillCode{}, err
	}
	for _, row := range rows {
		if row.id == id {
			entry := row.c.entry(id, now)
			return AutofillCode{Code: entry.Code, ExpiresAt: entry.ExpiresAt, ServerTime: now.Unix()}, nil
		}
	}
	return AutofillCode{}, ErrNotFound
}
