package vault

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalid   = errors.New("invalid input")
	ErrDuplicate = errors.New("entry already exists")
	ErrNotFound  = errors.New("entry not found")
)

func invalid(message string) error { return fmt.Errorf("%w: %s", ErrInvalid, message) }

type Input struct {
	Origins []string `json:"origins"`
	Rules   []Rule   `json:"rules"`
	Issuer  *string  `json:"issuer"`
	Account *string  `json:"account"`
	Secret  string   `json:"secret"`
	URI     string   `json:"uri"`
}

type Entry struct {
	Origins   []string `json:"origins"`
	Rules     []Rule   `json:"rules"`
	ID        int64    `json:"id"`
	Issuer    string   `json:"issuer"`
	Account   string   `json:"account"`
	Code      string   `json:"code"`
	ExpiresAt int64    `json:"expiresAt"`
	Period    int      `json:"period"`
}

type Candidate struct {
	Index    int    `json:"index"`
	Issuer   string `json:"issuer"`
	Account  string `json:"account"`
	Status   string `json:"status"`
	Rules    []Rule `json:"rules,omitempty"`
	CanMerge bool   `json:"canMerge,omitempty"`
}

type Selection struct {
	Index         int  `json:"index"`
	AllowConflict bool `json:"allowConflict"`
	MergeRules    bool `json:"mergeRules"`
}

type credential struct {
	Origins         []string `json:"origins,omitempty"`
	Rules           []Rule   `json:"rules,omitempty"`
	Issuer, Account string
	Seed            []byte
	Algorithm       string
	Digits, Period  int
}

func (c *credential) validate() error {
	c.Issuer = strings.TrimSpace(c.Issuer)
	c.Account = strings.TrimSpace(c.Account)
	if c.Account == "" {
		return invalid("account is required")
	}
	for _, label := range []string{c.Issuer, c.Account} {
		if len(label) > 4096 || !utf8.ValidString(label) || strings.IndexFunc(label, unicode.IsControl) >= 0 {
			return invalid("invalid account or issuer label")
		}
	}
	if len(c.Seed) == 0 || len(c.Seed) > 4096 {
		return invalid("invalid secret length")
	}
	switch c.Algorithm {
	case "SHA1", "SHA256", "SHA512":
	default:
		return invalid("unsupported TOTP algorithm")
	}
	if c.Digits < 6 || c.Digits > 8 {
		return invalid("unsupported TOTP digit count")
	}
	if c.Period < 1 || c.Period > 2147483647 {
		return invalid("invalid TOTP period")
	}
	var err error
	c.Origins, err = normalizeOrigins(c.Origins)
	if err != nil {
		return err
	}
	if c.Rules != nil {
		c.Rules, err = normalizeRules(c.Rules)
	}
	return err
}

func decodeSeed(secret string) ([]byte, error) {
	if len(secret) > 16384 {
		return nil, invalid("invalid secret length")
	}
	secret = strings.ToUpper(strings.Join(strings.Fields(secret), ""))
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	if strings.HasSuffix(secret, "=") {
		enc = base32.StdEncoding
	}
	seed, err := enc.DecodeString(secret)
	if err != nil || len(seed) == 0 || enc.EncodeToString(seed) != secret {
		return nil, invalid("invalid base32 secret")
	}
	return seed, nil
}

func parseInput(in Input) (credential, error) {
	var result credential
	if strings.TrimSpace(in.URI) != "" {
		if strings.TrimSpace(in.Secret) != "" {
			return credential{}, invalid("provide one URI or one manual secret")
		}
		c, err := parseBatch([]string{in.URI})
		if err != nil {
			return credential{}, err
		}
		if len(c) != 1 {
			return credential{}, invalid("use import for multiple entries")
		}
		result = c[0]
	} else {
		seed, err := decodeSeed(in.Secret)
		if err != nil {
			return credential{}, err
		}
		result = credential{Seed: seed, Algorithm: "SHA1", Digits: 6, Period: 30}
	}
	if in.Issuer != nil {
		result.Issuer = *in.Issuer
	}
	if in.Account != nil {
		result.Account = *in.Account
	}
	if in.Origins != nil && in.Rules != nil {
		return credential{}, invalid("provide rules or legacy origins, not both")
	}
	result.Origins, result.Rules = in.Origins, in.Rules
	err := result.validate()
	return result, err
}

func splitLabel(label, issuer string) (string, string, error) {
	issuer = strings.TrimSpace(issuer)
	// An explicit issuer disambiguates labels whose issuer itself contains a colon.
	if issuer != "" {
		if account, ok := strings.CutPrefix(label, issuer+":"); ok {
			return issuer, strings.TrimSpace(account), nil
		}
	}
	prefix, account, found := strings.Cut(label, ":")
	if !found {
		return issuer, strings.TrimSpace(label), nil
	}
	prefix = strings.TrimSpace(prefix)
	if issuer != "" && prefix != issuer {
		return "", "", invalid("issuer and account prefix disagree")
	}
	return prefix, strings.TrimSpace(account), nil
}

func parseOTP(u *url.URL, q url.Values) (credential, error) {
	if !strings.EqualFold(u.Host, "totp") {
		return credential{}, invalid("unsupported OTP type (only TOTP is supported)")
	}
	issuer, account, err := splitLabel(strings.TrimPrefix(u.Path, "/"), q.Get("issuer"))
	if err != nil {
		return credential{}, err
	}
	seed, err := decodeSeed(q.Get("secret"))
	if err != nil {
		return credential{}, err
	}
	c := credential{Issuer: issuer, Account: account, Seed: seed, Algorithm: "SHA1", Digits: 6, Period: 30}
	if q.Has("counter") {
		return credential{}, invalid("unsupported counter-based OTP")
	}
	if q.Has("encoder") {
		return credential{}, invalid("unsupported OTP encoder")
	}
	if q.Has("algorithm") {
		c.Algorithm = strings.ToUpper(q.Get("algorithm"))
	}
	if q.Has("digits") {
		c.Digits, err = strconv.Atoi(q.Get("digits"))
		if err != nil {
			return credential{}, invalid("invalid TOTP digit count")
		}
	}
	if q.Has("period") {
		c.Period, err = strconv.Atoi(q.Get("period"))
		if err != nil {
			return credential{}, invalid("invalid TOTP period")
		}
	}
	err = c.validate()
	return c, err
}

func (c credential) entry(id int64, now time.Time) Entry {
	var makeHash func() hash.Hash
	switch c.Algorithm {
	case "SHA1":
		makeHash = sha1.New
	case "SHA256":
		makeHash = sha256.New
	case "SHA512":
		makeHash = sha512.New
	}
	counter := now.Unix() / int64(c.Period)
	mac := hmac.New(makeHash, c.Seed)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(counter)))
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 15
	value := binary.BigEndian.Uint32(digest[offset:]) & 0x7fffffff
	mod := uint32(math.Pow10(c.Digits))
	return Entry{Origins: c.Origins, Rules: c.bindingRules(), ID: id, Issuer: c.Issuer, Account: c.Account, Code: fmt.Sprintf("%0*d", c.Digits, value%mod), ExpiresAt: (counter + 1) * int64(c.Period), Period: c.Period}
}
