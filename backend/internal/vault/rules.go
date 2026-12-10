package vault

import (
	"encoding/hex"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxRules = 64
const maxRuleURL = 2048

const (
	ruleSite   = "site"
	ruleExact  = "exact"
	rulePrefix = "prefix"
)

// Rule is a binding to an origin, an exact page, or a segment-safe prefix.
type Rule struct {
	URL  string `json:"url"`
	Mode string `json:"mode"`
}

type pageURL struct{ origin, path, route string }

func (p pageURL) String() string {
	if p.route != "" {
		return p.origin + p.path + "#" + p.route
	}
	return p.origin + p.path
}

func parsePage(raw string) (pageURL, error) {
	bad := invalid("invalid autofill page URL")
	if len(raw) > maxRuleURL || strings.ContainsAny(raw, "?\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return pageURL{}, bad
	}
	main, route, hash := strings.Cut(raw, "#")
	u, err := url.Parse(main)
	if err != nil || u.Host == "" || u.User != nil {
		return pageURL{}, bad
	}
	origin, err := normalizeOrigin(u.Scheme + "://" + u.Host)
	if err != nil {
		return pageURL{}, bad
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	path, ok := canonicalRoute(path)
	if !ok {
		return pageURL{}, bad
	}
	if hash {
		route, ok = canonicalRoute(route)
		if !ok {
			return pageURL{}, bad
		}
	}
	p := pageURL{origin, path, route}
	if len(p.String()) > maxRuleURL {
		return pageURL{}, bad
	}
	return p, nil
}

func canonicalRoute(raw string) (string, bool) {
	if !strings.HasPrefix(raw, "/") || strings.Contains(raw, "//") {
		return "", false
	}
	parts := strings.Split(raw, "/")
	for i, part := range parts {
		decoded, err := url.PathUnescape(part)
		// Reject ambiguous separators, double encoding and dot-segment traversal.
		if err != nil || !utf8.ValidString(decoded) || strings.IndexFunc(decoded, unicode.IsControl) >= 0 || strings.ContainsAny(decoded, `/\?#%`) || decoded == "." || decoded == ".." {
			return "", false
		}
		parts[i] = canonicalSegment(part)
	}
	return strings.Join(parts, "/"), true
}

func canonicalSegment(segment string) string {
	const digits = "0123456789ABCDEF"
	var out strings.Builder
	for i := 0; i < len(segment); i++ {
		b := segment[i]
		if b == '%' {
			var decoded [1]byte
			_, _ = hex.Decode(decoded[:], []byte(segment[i+1:i+3])) // validated by PathUnescape
			i += 2
			b = decoded[0]
			// Escaped reserved characters are not equivalent to the literal bytes.
			if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || strings.IndexByte("-._~", b) >= 0 {
				out.WriteByte(b)
				continue
			}
		} else if b >= '!' && b <= '~' {
			out.WriteByte(b)
			continue
		}
		out.WriteByte('%')
		out.WriteByte(digits[b>>4])
		out.WriteByte(digits[b&15])
	}
	return out.String()
}

func normalizeRules(values []Rule) ([]Rule, error) {
	if len(values) > maxRules {
		return nil, invalid("too many autofill rules")
	}
	rules := make([]Rule, 0, len(values))
	seen := make(map[Rule]bool, len(values))
	for _, rule := range values {
		rule.URL = strings.TrimSpace(rule.URL)
		if len(rule.URL) > maxRuleURL {
			return nil, invalid("autofill rule URL is too long")
		}
		switch rule.Mode {
		case ruleSite:
			origin, err := normalizeOrigin(rule.URL)
			if err != nil {
				return nil, err
			}
			rule.URL = origin
		case ruleExact, rulePrefix:
			page, err := parsePage(rule.URL)
			if err != nil {
				return nil, err
			}
			rule.URL = page.String()
		default:
			return nil, invalid("invalid autofill rule mode")
		}
		if !seen[rule] {
			rules = append(rules, rule)
			seen[rule] = true
		}
	}
	return rules, nil
}

func (c credential) bindingRules() []Rule {
	if len(c.Origins) == 0 && c.Rules != nil {
		return c.Rules
	}
	rules := make([]Rule, 0, len(c.Origins)+len(c.Rules))
	for _, origin := range c.Origins {
		rules = append(rules, Rule{origin, ruleSite})
	}
	return append(rules, c.Rules...)
}

func segmentPrefix(prefix, path string) bool {
	if prefix == path {
		return true
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return strings.HasPrefix(path, prefix)
}

func rulePriority(rule Rule, page pageURL) int {
	if rule.Mode == ruleSite {
		if rule.URL == page.origin {
			return 1
		}
		return 0
	}
	target, err := parsePage(rule.URL)
	if err != nil || target.origin != page.origin {
		return 0
	}
	if rule.Mode == ruleExact {
		if target == page {
			return maxRuleURL + 2
		}
		return 0
	}
	if target.route != "" {
		if target.path == page.path && segmentPrefix(target.route, page.route) {
			return 1 + len(target.route)
		}
	} else if page.route == "" && segmentPrefix(target.path, page.path) {
		return 1 + len(target.path)
	}
	return 0
}
