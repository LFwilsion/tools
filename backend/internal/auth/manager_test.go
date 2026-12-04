package auth

import (
	"encoding/base64"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func login(t *testing.T, m *Manager) string {
	t.Helper()
	token, ok := m.Login("test-admin", "correct password")
	if !ok || token == "" {
		t.Fatal("expected a session")
	}
	return token
}

func TestSessionLifecycle(t *testing.T) {
	m := New("test-admin", "correct password")
	if token, ok := m.Login("test-admin", "wrong"); ok || token != "" {
		t.Fatal("incorrect password issued a session")
	}
	a, b := login(t, m), login(t, m)
	if raw, err := base64.RawURLEncoding.DecodeString(a); err != nil || len(raw) != 32 || a == b {
		t.Fatal("expected distinct 256-bit session tokens")
	}
	if !m.Valid(a) || m.Valid("") || m.Valid(a+"x") || m.Valid(b[:len(b)-1]) {
		t.Fatal("unexpected token validation")
	}
	m.Revoke("")
	m.Revoke(a)
	m.Revoke(a)
	if m.Valid(a) || !m.Valid(b) {
		t.Fatal("revocation must affect only the supplied session")
	}
}

func TestEmptyPasswordDisablesLogin(t *testing.T) {
	m := New("test-admin", "")
	if m.AllowLogin() {
		t.Fatal("empty configuration permits login attempts")
	}
	if token, ok := m.Login("test-admin", ""); ok || token != "" {
		t.Fatal("empty password authenticated")
	}
}

func TestFixedSessionExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New("test-admin", "correct password")
		active, unused := login(t, m), login(t, m)
		time.Sleep(24 * time.Hour)
		if !m.Valid(active) {
			t.Fatal("session must survive a day without activity")
		}
		time.Sleep(6*24*time.Hour - time.Nanosecond)
		if !m.Valid(active) || !m.Valid(unused) {
			t.Fatal("session expired before seven days")
		}
		time.Sleep(time.Nanosecond)
		if m.Valid(active) || m.Valid(unused) {
			t.Fatal("session survived its seven-day deadline")
		}
	})
}

func TestConcurrentRevocation(t *testing.T) {
	m := New("test-admin", "correct password")
	token := login(t, m)
	var workers sync.WaitGroup
	start := make(chan struct{})
	for range 32 {
		workers.Go(func() {
			<-start
			m.Valid(token)
			m.Revoke(token)
			if m.Valid(token) {
				t.Error("revoked session became valid again")
			}
		})
	}
	close(start)
	workers.Wait()
}

func TestLoginThrottle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New("test-admin", "correct password")
		for range 10 {
			if !m.AllowLogin() {
				t.Fatal("preflight consumed an attempt")
			}
		}
		for range 4 {
			m.Login("test-admin", "wrong")
		}
		time.Sleep(30 * time.Second)
		token := login(t, m)
		m.Login("test-admin", "wrong")
		if m.AllowLogin() {
			t.Fatal("success cleared recent failures")
		}
		if denied, ok := m.Login("test-admin", "correct password"); ok || denied != "" {
			t.Fatal("direct Login bypassed the throttle")
		}
		if !m.Valid(token) {
			t.Fatal("throttling invalidated an existing session")
		}
		time.Sleep(30 * time.Second)
		for range 4 {
			if !m.AllowLogin() {
				t.Fatal("older failures did not expire on time")
			}
			m.Login("test-admin", "wrong")
		}
		if m.AllowLogin() {
			t.Fatal("newer failure expired too early")
		}
	})
}

func TestConcurrentAdmission(t *testing.T) {
	m := New("test-admin", "correct password")
	var admitted atomic.Int32
	var workers sync.WaitGroup
	start := make(chan struct{})
	for range 40 {
		workers.Go(func() {
			<-start
			if m.reserveAttempt() != nil {
				admitted.Add(1)
			}
		})
	}
	close(start)
	workers.Wait()
	if got := admitted.Load(); got != 5 || m.AllowLogin() {
		t.Fatalf("admitted %d concurrent attempts, want 5", got)
	}
	if _, ok := m.Login("test-admin", "correct password"); ok {
		t.Fatal("Login ignored occupied verification slots")
	}
}

func TestSessionLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New("test-admin", "correct password")
		oldest := login(t, m)
		var latest string
		for range 8 {
			time.Sleep(time.Second)
			latest = login(t, m)
		}
		if m.Valid(oldest) || !m.Valid(latest) || len(m.sessions) != 8 {
			t.Fatal("expected eight sessions after evicting the oldest")
		}
	})
}
