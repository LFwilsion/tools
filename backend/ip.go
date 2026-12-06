package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"
)

type ipState struct {
	mu       sync.Mutex
	cache    map[netip.Addr]ipResult
	window   time.Time
	requests int
	inFlight int
}

func (a *application) ipTime() time.Time {
	if a.ipNow != nil {
		return a.ipNow().UTC()
	}
	return time.Now().UTC()
}

type ipResult struct {
	IP           string    `json:"ip"`
	Type         string    `json:"type"`
	Scope        string    `json:"scope"`
	Country      string    `json:"country"`
	Region       string    `json:"region"`
	City         string    `json:"city"`
	ISP          string    `json:"isp"`
	Organization string    `json:"organization"`
	ASN          *int64    `json:"asn"`
	Timezone     string    `json:"timezone"`
	Source       string    `json:"source"`
	QueriedAt    time.Time `json:"queriedAt"`
}

var ipReserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}
var ipGlobalV6 = netip.MustParsePrefix("2000::/3")

func ipScope(ip netip.Addr) string {
	switch {
	case ip.IsLoopback():
		return "loopback"
	case ip.IsPrivate():
		return "private"
	case ip.IsLinkLocalUnicast():
		return "link-local"
	case !ip.IsGlobalUnicast():
		return "reserved"
	case ip.Is6() && !ipGlobalV6.Contains(ip):
		return "reserved"
	}
	for _, p := range ipReserved {
		if p.Contains(ip) {
			return "reserved"
		}
	}
	return "public"
}
func (a *application) lookupIP(w http.ResponseWriter, r *http.Request) {
	values, err := neturlQuery(r)
	if err || len(values) != 1 {
		failure(w, 400, "请输入有效的 IP 地址")
		return
	}
	ip, e := netip.ParseAddr(values[0])
	if e != nil || ip.Zone() != "" {
		failure(w, 400, "请输入有效的 IP 地址")
		return
	}
	ip = ip.Unmap()
	typ := "IPv6"
	if ip.Is4() {
		typ = "IPv4"
	}
	result := ipResult{IP: ip.String(), Type: typ, Scope: ipScope(ip), Source: "local", QueriedAt: a.ipTime()}
	if result.Scope == "public" {
		state := &a.ipState
		state.mu.Lock()
		now := a.ipTime()
		if cached, ok := state.cache[ip]; ok && now.Sub(cached.QueriedAt) < 5*time.Minute {
			state.mu.Unlock()
			jsonReply(w, 200, cached)
			return
		}
		if state.window.IsZero() || now.Sub(state.window) >= time.Minute {
			state.window = now
			state.requests = 0
		}
		if state.requests >= 10 || state.inFlight >= 3 {
			state.mu.Unlock()
			w.Header().Set("Retry-After", "60")
			failure(w, 429, "查询过于频繁，请稍后再试")
			return
		}
		state.requests++
		state.inFlight++
		state.mu.Unlock()
		defer func() { state.mu.Lock(); state.inFlight--; state.mu.Unlock() }()

		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipwho.is/"+ip.String(), nil)
		client := http.Client{Timeout: 6 * time.Second}
		if a.ipClient != nil {
			client = *a.ipClient
		}
		client.Timeout = 6 * time.Second
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		resp, err := client.Do(req)
		if err != nil {
			failure(w, 502, "IP 查询服务暂不可用")
			return
		}
		defer resp.Body.Close()
		var provider struct {
			Success    bool   `json:"success"`
			IP         string `json:"ip"`
			Country    string `json:"country"`
			Region     string `json:"region"`
			City       string `json:"city"`
			Connection struct {
				ASN *int64 `json:"asn"`
				Org string `json:"org"`
				ISP string `json:"isp"`
			} `json:"connection"`
			Timezone struct {
				ID string `json:"id"`
			} `json:"timezone"`
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			failure(w, 502, "IP 查询服务额度已用尽，请稍后再试")
			return
		}
		if resp.StatusCode != http.StatusOK {
			failure(w, 502, "IP 查询服务暂不可用")
			return
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 65537))
		if readErr != nil || len(body) > 65536 || json.Unmarshal(body, &provider) != nil || !provider.Success {
			failure(w, 502, "IP 查询服务暂不可用")
			return
		}
		returnedIP, parseErr := netip.ParseAddr(provider.IP)
		if parseErr != nil || returnedIP.Unmap() != ip {
			failure(w, 502, "IP 查询服务暂不可用")
			return
		}
		result.Source = "ipwho.is"
		result.Country = provider.Country
		result.Region = provider.Region
		result.City = provider.City
		result.ISP = provider.Connection.ISP
		result.Organization = provider.Connection.Org
		result.ASN = provider.Connection.ASN
		result.Timezone = provider.Timezone.ID
		result.QueriedAt = a.ipTime()
		state.mu.Lock()
		if state.cache == nil {
			state.cache = make(map[netip.Addr]ipResult)
		}
		for key, entry := range state.cache {
			if result.QueriedAt.Sub(entry.QueriedAt) >= 5*time.Minute {
				delete(state.cache, key)
			}
		}
		if len(state.cache) >= 128 {
			var oldest netip.Addr
			var when time.Time
			for key, entry := range state.cache {
				if !oldest.IsValid() || entry.QueriedAt.Before(when) {
					oldest = key
					when = entry.QueriedAt
				}
			}
			delete(state.cache, oldest)
		}
		state.cache[ip] = result
		state.mu.Unlock()
	}
	jsonReply(w, 200, result)
}
func neturlQuery(r *http.Request) ([]string, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	return q["address"], err != nil
}
