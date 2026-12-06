package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestIPCacheEvictsOldestUnexpiredEntry(t *testing.T) {
	now := time.Now().UTC()
	app := &application{ipNow: func() time.Time { return now }}
	app.ipState.cache = make(map[netip.Addr]ipResult)
	for i := 1; i <= 128; i++ {
		ip := netip.MustParseAddr(fmt.Sprintf("8.8.4.%d", i))
		app.ipState.cache[ip] = ipResult{IP: ip.String(), QueriedAt: now.Add(-4*time.Minute + time.Duration(i)*time.Second)}
	}
	oldest := netip.MustParseAddr("8.8.4.1")
	app.ipClient = &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"ip":"1.1.1.1"}`)), Header: make(http.Header)}, nil
	})}
	h, cookie := ipTestHandler(t, app)
	w := ipRequest(h, cookie, "/api/ip?address=1.1.1.1")
	if w.Code != http.StatusOK {
		t.Fatalf("lookup: %d", w.Code)
	}
	if len(app.ipState.cache) != 128 {
		t.Fatalf("cache size: %d", len(app.ipState.cache))
	}
	if _, exists := app.ipState.cache[oldest]; exists {
		t.Fatal("oldest unexpired entry was not evicted")
	}
	if _, exists := app.ipState.cache[netip.MustParseAddr("1.1.1.1")]; !exists {
		t.Fatal("new result was not cached")
	}
	if _, exists := app.ipState.cache[netip.MustParseAddr("8.8.4.2")]; !exists {
		t.Fatal("unrelated unexpired entry was evicted")
	}
}

func TestIPConcurrentLimitReleasesCancelledRequests(t *testing.T) {
	started := make(chan struct{}, 4)
	app := &application{ipClient: &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}}
	h, cookie := ipTestHandler(t, app)
	done := make(chan int, 4)
	cancels := make([]context.CancelFunc, 0, 4)
	defer func() {
		for _, cancel := range cancels {
			cancel()
		}
	}()
	launch := func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancels = append(cancels, cancel)
		r := httptest.NewRequest(http.MethodGet, "/api/ip?address=8.8.8.8", nil).WithContext(ctx)
		r.AddCookie(cookie)
		go func() { w := httptest.NewRecorder(); h.ServeHTTP(w, r); done <- w.Code }()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("upstream did not start")
		}
	}
	for i := 0; i < 3; i++ {
		launch()
	}
	if w := ipRequest(h, cookie, "/api/ip?address=1.1.1.1"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("fourth concurrent request: %d", w.Code)
	}
	for _, cancel := range cancels {
		cancel()
	}
	for i := 0; i < 3; i++ {
		select {
		case code := <-done:
			if code != http.StatusBadGateway {
				t.Fatalf("cancelled status: %d", code)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("cancelled request did not finish")
		}
	}
	app.ipState.mu.Lock()
	remaining := app.ipState.inFlight
	app.ipState.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("leaked in-flight slots: %d", remaining)
	}
	launch()
	cancels[len(cancels)-1]()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("new request did not finish")
	}
}

func TestIPUpstreamDeadlineStopsSlowProvider(t *testing.T) {
	app := &application{ipClient: &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}}
	h, cookie := ipTestHandler(t, app)
	start := time.Now()
	w := ipRequest(h, cookie, "/api/ip?address=8.8.8.8")
	elapsed := time.Since(start)
	if w.Code != http.StatusBadGateway || elapsed < 5*time.Second || elapsed > 10*time.Second {
		t.Fatalf("deadline response: status=%d elapsed=%s", w.Code, elapsed)
	}
	if app.ipState.inFlight != 0 {
		t.Fatal("deadline leaked in-flight slot")
	}
}
