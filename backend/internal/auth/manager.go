// Package auth manages in-memory sessions for one personal administrator.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"sync"
	"time"
)

const (
	Lifetime    = 7 * 24 * time.Hour
	maxSessions = 8
	tokenBytes  = 32
)

type attempt struct {
	inFlight   bool
	retryAfter time.Time
}

// Manager is safe for concurrent use. Its zero value disables authentication.
// A Manager must not be copied after first use.
type Manager struct {
	usernameHash [sha256.Size]byte
	salt         [16]byte
	passwordHash []byte

	mu       sync.Mutex
	attempts [5]attempt
	sessions map[[sha256.Size]byte]time.Time
}

// New configures the credentials. An empty credential disables authentication.
func New(username, password string) *Manager {
	if username == "" || password == "" {
		return &Manager{}
	}
	m := &Manager{sessions: make(map[[sha256.Size]byte]time.Time)}
	m.usernameHash = sha256.Sum256([]byte(username))
	rand.Read(m.salt[:])
	m.passwordHash = m.derive(password)
	return m
}

func (m *Manager) derive(password string) []byte {
	key, err := pbkdf2.Key(sha256.New, password, m.salt[:], 600_000, sha256.Size)
	if err != nil {
		panic(err) // The hash, salt size, iteration count and key size are fixed.
	}
	return key
}

// AllowLogin reports whether a password check could start now. It is an
// advisory preflight for handlers and neither reserves nor consumes an attempt.
// Login enforces the same global limit atomically, even without a preflight.
// Five slots are shared across all clients. Each in-flight check holds one
// slot. A failure holds its slot for one more minute, and success immediately
// releases its own slot. Rejected attempts do not prolong the cooldown.
func (m *Manager) AllowLogin() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.availableAttempt() != nil
}

// availableAttempt requires m.mu.
func (m *Manager) availableAttempt() *attempt {
	if len(m.passwordHash) == 0 {
		return nil
	}
	now := time.Now()
	for i := range m.attempts {
		a := &m.attempts[i]
		if !a.inFlight && !now.Before(a.retryAfter) {
			return a
		}
	}
	return nil
}

func (m *Manager) reserveAttempt() *attempt {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.availableAttempt()
	if a != nil {
		a.inFlight = true
	}
	return a
}

// Login returns a fresh bearer token on success. A denied or incorrect
// password check returns ("", false). At most eight sessions are retained.
// A ninth live session displaces the oldest by issuance time.
func (m *Manager) Login(username, password string) (token string, ok bool) {
	a := m.reserveAttempt()
	if a == nil {
		return "", false
	}
	userHash := sha256.Sum256([]byte(username))
	userOK := subtle.ConstantTimeCompare(userHash[:], m.usernameHash[:])
	passwordOK := subtle.ConstantTimeCompare(m.derive(password), m.passwordHash)
	if userOK&passwordOK == 1 {
		var raw [tokenBytes]byte
		rand.Read(raw[:])
		token = base64.RawURLEncoding.EncodeToString(raw[:])
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	a.inFlight = false
	if token == "" {
		a.retryAfter = now.Add(time.Minute)
		return "", false
	}
	var oldest [sha256.Size]byte
	var earliest time.Time
	for hash, expiry := range m.sessions {
		if !now.Before(expiry) {
			delete(m.sessions, hash)
			continue
		}
		if earliest.IsZero() || expiry.Before(earliest) {
			oldest, earliest = hash, expiry
		}
	}
	if len(m.sessions) >= maxSessions {
		delete(m.sessions, oldest)
	}
	m.sessions[sha256.Sum256([]byte(token))] = now.Add(Lifetime)
	return token, true
}

// ExpiresAt returns the fixed deadline of a live session, or the zero time.
func (m *Manager) ExpiresAt(token string) time.Time {
	if len(token) != base64.RawURLEncoding.EncodedLen(tokenBytes) {
		return time.Time{}
	}
	hash := sha256.Sum256([]byte(token))
	m.mu.Lock()
	defer m.mu.Unlock()
	expiry, ok := m.sessions[hash]
	if ok && !time.Now().Before(expiry) {
		delete(m.sessions, hash)
		return time.Time{}
	}
	return expiry
}

func (m *Manager) Valid(token string) bool {
	return !m.ExpiresAt(token).IsZero()
}

// Revoke immediately invalidates the supplied token.
func (m *Manager) Revoke(token string) {
	if len(token) != base64.RawURLEncoding.EncodedLen(tokenBytes) {
		return
	}
	hash := sha256.Sum256([]byte(token))
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, hash)
}
