package vault

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"
)

// The Google Authenticator MigrationPayload uses two flat protobuf messages.
// Bound every read to its enclosing message, including unknown extension fields.
type field struct {
	number, wire int
	value        uint64
	data         []byte
}

var errProto = invalid("malformed migration protobuf")

func nextField(data []byte) (field, []byte, error) {
	tag, n := binary.Uvarint(data)
	if n <= 0 || tag>>3 == 0 || tag>>3 >= 1<<29 {
		return field{}, nil, errProto
	}
	data = data[n:]
	f := field{number: int(tag >> 3), wire: int(tag & 7)}
	switch f.wire {
	case 0:
		f.value, n = binary.Uvarint(data)
		if n <= 0 {
			return field{}, nil, errProto
		}
		data = data[n:]
	case 1, 5:
		size := 8
		if f.wire == 5 {
			size = 4
		}
		if len(data) < size {
			return field{}, nil, errProto
		}
		data = data[size:]
	case 2:
		size, n := binary.Uvarint(data)
		if n <= 0 || size > uint64(len(data)-n) {
			return field{}, nil, errProto
		}
		data = data[n:]
		f.data = data[:int(size)]
		data = data[int(size):]
	default:
		return field{}, nil, errProto
	}
	return f, data, nil
}

type migrationPart struct {
	entries     []credential
	size, index int
	version     uint64
	id          int32
	hasID       bool
}

func decodeMigration(encoded string) (migrationPart, error) {
	// Some QR producers leave '+' unescaped in the query. ParseQuery maps it to a space.
	encoded = strings.ReplaceAll(encoded, " ", "+")
	var data []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		data, err = enc.Strict().DecodeString(encoded)
		if err == nil {
			break
		}
	}
	if err != nil {
		return migrationPart{}, invalid("invalid migration encoding")
	}
	part := migrationPart{size: 1}
	var seen [6]bool
	for len(data) > 0 {
		var f field
		f, data, err = nextField(data)
		if err != nil {
			return migrationPart{}, err
		}
		if f.number >= len(seen) {
			continue
		}
		if f.number == 1 {
			if f.wire != 2 || len(part.entries) >= maxItems {
				return migrationPart{}, errProto
			}
			c, err := decodeParameters(f.data)
			if err != nil {
				return migrationPart{}, err
			}
			part.entries = append(part.entries, c)
			continue
		}
		if seen[f.number] || f.wire != 0 {
			return migrationPart{}, errProto
		}
		seen[f.number] = true
		switch f.number {
		case 2:
			if f.value != 1 && f.value != 2 {
				return migrationPart{}, fmt.Errorf("%w: 暂不支持迁移版本 %d（支持 1 和 2）", ErrInvalid, f.value)
			}
			part.version = f.value
		case 3:
			if f.value == 0 || f.value > maxItems {
				return migrationPart{}, invalid("invalid migration batch size")
			}
			part.size = int(f.value)
		case 4:
			if f.value >= maxItems {
				return migrationPart{}, invalid("invalid migration part index")
			}
			part.index = int(f.value)
		case 5:
			// batch_id is int32. Accept both sign-extended and 32-bit forms of negative IDs.
			if f.value > 0xffffffff && f.value != uint64(int64(int32(f.value))) {
				return migrationPart{}, errProto
			}
			part.id = int32(f.value)
			part.hasID = true
		}
	}
	if len(part.entries) == 0 {
		return migrationPart{}, invalid("migration part contains no accounts")
	}
	if part.index >= part.size {
		return migrationPart{}, invalid("migration part index exceeds batch size")
	}
	if part.size > 1 && (!seen[2] || !seen[5]) {
		return migrationPart{}, invalid("multipart migration requires a version and batch ID")
	}
	return part, nil
}

func decodeParameters(data []byte) (credential, error) {
	c := credential{Algorithm: "SHA1", Digits: 6, Period: 30}
	var seen [8]bool
	var kind uint64
	var counter uint64
	for len(data) > 0 {
		f, rest, err := nextField(data)
		if err != nil {
			return credential{}, err
		}
		data = rest
		if f.number >= len(seen) {
			continue
		}
		if seen[f.number] {
			return credential{}, errProto
		}
		seen[f.number] = true
		if f.number <= 3 {
			if f.wire != 2 {
				return credential{}, errProto
			}
			switch f.number {
			case 1:
				c.Seed = f.data
			case 2, 3:
				if !utf8.Valid(f.data) {
					return credential{}, errProto
				}
				if f.number == 2 {
					c.Account = string(f.data)
				} else {
					c.Issuer = string(f.data)
				}
			}
			continue
		}
		if f.wire != 0 {
			return credential{}, errProto
		}
		switch f.number {
		case 4:
			switch f.value {
			case 0, 1:
			case 2:
				c.Algorithm = "SHA256"
			case 3:
				c.Algorithm = "SHA512"
			default:
				return credential{}, invalid("unsupported migration OTP algorithm")
			}
		case 5:
			switch f.value {
			case 0, 1:
			case 2:
				c.Digits = 8
			case 3:
				c.Digits = 7
			default:
				return credential{}, invalid("unsupported migration OTP digit count")
			}
		case 6:
			kind = f.value
		case 7:
			counter = f.value
		}
	}
	if kind != 2 || counter != 0 {
		return credential{}, invalid("unsupported migration OTP type (only TOTP is supported)")
	}
	// In MigrationPayload, name is a free-form label separate from issuer.
	if issuer, account, err := splitLabel(c.Account, c.Issuer); err == nil {
		c.Issuer, c.Account = issuer, account
	}
	if err := c.validate(); err != nil {
		return credential{}, err
	}
	return c, nil
}
