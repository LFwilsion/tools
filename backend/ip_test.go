package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"tools/internal/auth"
)

func ipTestHandler(t *testing.T, app *application) (http.Handler, *http.Cookie) {
	t.Helper()
	app.sessions = auth.New("owner", "test-password")
	tok, ok := app.sessions.Login("owner", "test-password")
	if !ok {
		t.Fatal("login failed")
	}
	return app.routes(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("tools")}}), &http.Cookie{Name: sessionCookie, Value: tok}
}
func ipRequest(h http.Handler, cookie *http.Cookie, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

type ipTransport func(*http.Request) (*http.Response, error)

func (f ipTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestIPPublicProvider(t *testing.T) {
	for _, address := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		t.Run(address, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != "https://ipwho.is/"+address {
					t.Errorf("unexpected URL %s", r.URL)
				}
				deadline, ok := r.Context().Deadline()
				if !ok || time.Until(deadline) > 6*time.Second {
					t.Error("missing bounded deadline")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"ip":"` + address + `","country":"Example country","region":"Example region","city":"Example city","connection":{"asn":12345,"org":"Example org","isp":"Example ISP"},"timezone":{"id":"Etc/UTC"}}`)), Header: make(http.Header)}, nil
			})}
			h, c := ipTestHandler(t, &application{ipClient: client})
			w := ipRequest(h, c, "/api/ip?address="+url.QueryEscape(address))
			var out ipResult
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || calls != 1 || out.IP != address || out.Scope != "public" || out.Source != "ipwho.is" || out.Country != "Example country" || out.Region != "Example region" || out.City != "Example city" || out.ISP != "Example ISP" || out.Organization != "Example org" || (out.ASN == nil || *out.ASN != 12345) || out.Timezone != "Etc/UTC" || out.QueriedAt.IsZero() {
				t.Fatalf("provider: calls=%d code=%d out=%+v", calls, w.Code, out)
			}
		})
	}
}

func TestIPMissingASN(t *testing.T) {
	for _, connection := range []string{``, `,"connection":{}`, `,"connection":{"asn":null}`} {
		t.Run(connection, func(t *testing.T) {
			client := &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"ip":"8.8.8.8"` + connection + `}`)), Header: make(http.Header)}, nil
			})}
			h, c := ipTestHandler(t, &application{ipClient: client})
			for _, address := range []string{"8.8.8.8", "8.8.8.8", "127.0.0.1"} {
				w := ipRequest(h, c, "/api/ip?address="+address)
				var out map[string]json.RawMessage
				if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
					t.Fatal(err)
				}
				if w.Code != 200 || string(out["asn"]) != "null" {
					t.Fatalf("missing ASN must be JSON null: code=%d body=%s", w.Code, w.Body.String())
				}
			}
		})
	}
}

func TestIPRateAndExpiry(t *testing.T) {
	now := time.Now().UTC()
	calls := 0
	client := &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"ip":"` + strings.TrimPrefix(r.URL.Path, "/") + `"}`)), Header: make(http.Header)}, nil
	})}
	app := &application{ipClient: client, ipNow: func() time.Time { return now }}
	h, c := ipTestHandler(t, app)
	for _, s := range []string{"8.8.8.1", "8.8.8.2", "8.8.8.3", "8.8.8.4", "8.8.8.5", "8.8.8.6", "8.8.8.7", "8.8.8.8", "8.8.8.9", "8.8.8.10"} {
		if w := ipRequest(h, c, "/api/ip?address="+s); w.Code != 200 {
			t.Fatalf("request: %d", w.Code)
		}
	}
	if w := ipRequest(h, c, "/api/ip?address=8.8.8.11"); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limit %d", w.Code)
	}
	if w := ipRequest(h, c, "/api/ip?address=8.8.8.1"); w.Code != 200 || calls != 10 {
		t.Fatal("cached requests should not consume upstream quota")
	}
	now = now.Add(6 * time.Minute)
	if w := ipRequest(h, c, "/api/ip?address=8.8.8.1"); w.Code != 200 || calls != 11 {
		t.Fatal("expired cache should refresh")
	}
	for i := 0; i < 140; i++ {
		now = now.Add(time.Minute)
		ipRequest(h, c, "/api/ip?address=8.8."+fmt.Sprint(i/250)+"."+fmt.Sprint(i%250+1))
	}
	if len(app.ipState.cache) > 128 {
		t.Fatal("unbounded cache")
	}
}

func TestIPCache(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"ip":"8.8.8.8"}`)), Header: make(http.Header)}, nil
	})}
	h, c := ipTestHandler(t, &application{ipClient: client})
	first := ipRequest(h, c, "/api/ip?address=8.8.8.8")
	second := ipRequest(h, c, "/api/ip?address=::ffff:8.8.8.8")
	if first.Code != 200 || second.Code != 200 || calls != 1 || first.Body.String() != second.Body.String() {
		t.Fatalf("cache: status %d/%d calls %d", first.Code, second.Code, calls)
	}
}

func TestIPProviderFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		location string
	}{
		{"provider-false", 200, `{"success":false,"message":"sensitive provider detail"}`, ""},
		{"missing-success", 200, `{"ip":"8.8.8.8"}`, ""},
		{"wrong-address", 200, `{"success":true,"ip":"1.1.1.1"}`, ""},
		{"malformed", 200, `{`, ""}, {"http-error", 503, `{"success":true,"ip":"8.8.8.8"}`, ""},
		{"provider-rate-limit", 429, `{}`, ""},
		{"trailing-data", 200, `{"success":true,"ip":"8.8.8.8"} {}`, ""},
		{"oversize", 200, `{"success":true,"ip":"8.8.8.8","city":"` + strings.Repeat("x", 65536) + `"}`, ""},
		{"redirect", 302, `{}`, "https://example.invalid/private"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: ipTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				headers := make(http.Header)
				if tc.location != "" {
					headers.Set("Location", tc.location)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: headers}, nil
			})}
			h, c := ipTestHandler(t, &application{ipClient: client})
			w := ipRequest(h, c, "/api/ip?address=8.8.8.8")
			if w.Code != 502 || calls != 1 || strings.Contains(w.Body.String(), "sensitive") || !strings.Contains(w.Body.String(), `"error"`) {
				t.Fatalf("code=%d calls=%d body=%s", w.Code, calls, w.Body.String())
			}
		})
	}
}

func TestIPValidationAndSpecialRanges(t *testing.T) {
	h, c := ipTestHandler(t, &application{})
	for _, value := range []string{"", "example.com", "https://1.1.1.1", "1.1.1.1:80", "127.1", "01.1.1.1", " 1.1.1.1", "1.1.1.1/32", "fe80::1%en0", "[::1]"} {
		w := ipRequest(h, c, "/api/ip?address="+url.QueryEscape(value))
		if w.Code != 400 {
			t.Errorf("invalid %q: %d", value, w.Code)
		}
	}
	if w := ipRequest(h, c, "/api/ip?address=1.1.1.1&address=8.8.8.8"); w.Code != 400 {
		t.Errorf("duplicate: %d", w.Code)
	}
	for address, scope := range map[string]string{"10.1.2.3": "private", "fc00::1": "private", "::1": "loopback", "169.254.1.2": "link-local", "fe80::1": "link-local", "192.0.2.1": "reserved", "198.51.100.1": "reserved", "203.0.113.1": "reserved", "100.64.0.1": "reserved", "224.0.0.1": "reserved", "ff02::1": "reserved", "240.0.0.1": "reserved", "0.1.2.3": "reserved", "198.18.0.1": "reserved", "192.0.0.9": "reserved", "192.88.99.1": "reserved", "2001:db8::1": "reserved", "3fff::1": "reserved", "2001::1": "reserved", "2002::1": "reserved", "64:ff9b::1": "reserved", "100::1": "reserved", "::": "reserved", "::ffff:192.168.1.1": "private"} {
		w := ipRequest(h, c, "/api/ip?address="+url.QueryEscape(address))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 || out["scope"] != scope || out["source"] != "local" {
			t.Errorf("%s: %d %s", address, w.Code, w.Body.String())
		}
	}
}

func TestIPDetectionCSP(t *testing.T) {
	h, _ := ipTestHandler(t, &application{})
	w := ipRequest(h, nil, "/")
	want := "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self' https://4.ident.me https://6.ident.me https://api-ipv4.ip.sb https://api-ipv6.ip.sb; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
	if got := w.Header().Get("Content-Security-Policy"); got != want {
		t.Fatalf("CSP: %s", got)
	}
}

func TestIPAuthenticatedLocalLookup(t *testing.T) {
	h, c := ipTestHandler(t, &application{})
	if w := ipRequest(h, nil, "/api/ip?address=127.0.0.1"); w.Code != 401 {
		t.Fatalf("unauthenticated: %d", w.Code)
	}
	w := ipRequest(h, c, "/api/ip?address=127.0.0.1")
	if w.Code != 200 {
		t.Fatalf("local lookup: %d %s", w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["ip"] != "127.0.0.1" || out["scope"] != "loopback" || out["source"] != "local" || out["type"] != "IPv4" || len(out) != 12 {
		t.Fatalf("schema: %#v", out)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store")
	}
}
