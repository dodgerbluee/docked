package middleware

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterFixedWindow(t *testing.T) {
	l := NewRateLimiter(3, 50*time.Millisecond)

	for i := 0; i < 3; i++ {
		if !l.Allow("1.2.3.4") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("4th request within window must be refused")
	}
	// Different key is independent.
	if !l.Allow("5.6.7.8") {
		t.Fatal("other key must have its own budget")
	}
	time.Sleep(60 * time.Millisecond)
	if !l.Allow("1.2.3.4") {
		t.Fatal("window expiry must reset the budget")
	}
}

func TestRateLimiterIsNeverFull(t *testing.T) {
	l := NewRateLimiter(20, time.Hour)
	for range 20 {
		l.Allow("a")
	}
	for i := range 10100 {
		l.Allow(fmt.Sprintf("10.%d.%d.%d", i/62500, i/250%250, i%250))
	}
	if !l.Allow("203.0.113.200") {
		t.Fatal("a new address is refused after 10,100 others")
	}
	if l.Allow("a") {
		t.Fatal("exhausted key must stay exhausted")
	}
}

func TestForgedAddressesDoNotGetAroundALimit(t *testing.T) {
	_, private, _ := net.ParseCIDR("172.16.0.0/12")
	_, proxy, _ := net.ParseCIDR("192.0.2.10/32")
	count := func(peer string, trusted, likely []*net.IPNet, header func(i int) string) int {
		h := RealIPFrom(trusted, likely...)(RateLimit(NewRateLimiter(5, time.Hour), RESTTooManyRequests)(
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
		ok := 0
		for i := range 300 {
			req := httptest.NewRequest("POST", "/", nil)
			req.RemoteAddr = peer
			req.Header.Add("X-Forwarded-For", header(i))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code == 200 {
				ok++
			}
		}
		return ok
	}
	forged := func(i int) string { return fmt.Sprintf("10.9.%d.%d", i/250, i%250+1) }
	if n := count("198.51.100.9:1", nil, []*net.IPNet{private}, forged); n != 5 {
		t.Errorf("a direct client made %d requests, want 5", n)
	}
	if n := count("172.17.0.1:1", nil, []*net.IPNet{private}, forged); n != 50 {
		t.Errorf("an unconfigured proxy made %d requests, want 50", n)
	}
	if n := count("172.17.0.1:1", []*net.IPNet{proxy}, nil, forged); n != 5 {
		t.Errorf("a peer that is not the configured proxy made %d requests, want 5", n)
	}
	if n := count("192.0.2.10:1", []*net.IPNet{proxy}, nil, forged); n != 300 {
		t.Errorf("visitors behind the configured proxy made %d requests, want 300", n)
	}
	// The proxy appends the real address, on the same line or on its own.
	if n := count("192.0.2.10:1", []*net.IPNet{proxy}, nil, func(i int) string { return forged(i) + ", 203.0.113.5" }); n != 5 {
		t.Errorf("a visitor with an invented prefix made %d requests, want 5", n)
	}
}

func TestLastForwardedLineCounts(t *testing.T) {
	_, proxy, _ := net.ParseCIDR("192.0.2.10/32")
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.10:1"
	req.Header.Add("X-Forwarded-For", "1.2.3.4")
	req.Header.Add("X-Forwarded-For", "203.0.113.5")
	RealIPFrom([]*net.IPNet{proxy})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if got := ClientKeyFromRequest(r); got != "203.0.113.5" {
			t.Errorf("client = %s, want the address the proxy added", got)
		}
	})).ServeHTTP(httptest.NewRecorder(), req)
}

func TestClientKeyFromRequest(t *testing.T) {
	req, _ := http.NewRequest("GET", "http://x/graphql", nil)

	// Peer IP without the ephemeral port, so WS upgrades from one client
	// share a bucket.
	req.RemoteAddr = "203.0.113.7:54321"
	if got := ClientKeyFromRequest(req); got != "203.0.113.7" {
		t.Fatalf("peer key = %q, want 203.0.113.7", got)
	}

	// XFF is NOT consulted: RealIPFrom has already folded the trusted-proxy
	// view into RemoteAddr; anything left in the header is spoofable.
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 9.9.9.9")
	if got := ClientKeyFromRequest(req); got != "203.0.113.7" {
		t.Fatalf("key = %q, want 203.0.113.7 (header must be ignored)", got)
	}

	// No-port form written by RealIPFrom (bracketed for IPv6) is unwrapped.
	req.RemoteAddr = "[2001:db8::5]:0"
	if got := ClientKeyFromRequest(req); got != "2001:db8::5" {
		t.Fatalf("ipv6 key = %q, want 2001:db8::5", got)
	}
}

func TestRealIPFrom(t *testing.T) {
	trusted := []*net.IPNet{
		{IP: net.ParseIP("127.0.0.0"), Mask: net.CIDRMask(8, 32)},
		{IP: net.ParseIP("10.10.0.0"), Mask: net.CIDRMask(16, 32)},
	}
	serve := func(remoteAddr, xff, realIP string) string {
		var got string
		h := RealIPFrom(trusted)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.RemoteAddr
		}))
		req, _ := http.NewRequest("GET", "http://x/graphql", nil)
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		if realIP != "" {
			req.Header.Set("X-Real-IP", realIP)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		return got
	}

	// Trusted loopback proxy: rightmost XFF entry wins.
	if got := serve("127.0.0.1:4321", "1.2.3.4, 203.0.113.10", ""); got != "203.0.113.10:0" {
		t.Fatalf("trusted xff = %q, want 203.0.113.10:0", got)
	}
	// Trusted proxy, X-Real-IP fallback.
	if got := serve("10.10.1.2:1", "", "203.0.113.11"); got != "203.0.113.11:0" {
		t.Fatalf("trusted real-ip = %q, want 203.0.113.11:0", got)
	}
	// Untrusted internet peer: forged headers ignored, peer kept.
	if got := serve("198.51.100.9:443", "8.8.8.8", "9.9.9.9"); got != "198.51.100.9:443" {
		t.Fatalf("untrusted = %q, want 198.51.100.9:443 (headers ignored)", got)
	}
	// Trusted peer, garbage XFF: peer kept.
	if got := serve("127.0.0.1:1", "not-an-ip", ""); got != "127.0.0.1:1" {
		t.Fatalf("garbage xff = %q, want 127.0.0.1:1", got)
	}
}

func TestForwardedHostNeedsAProxy(t *testing.T) {
	_, own, _ := net.ParseCIDR("203.0.113.7/32")
	serve := func(peer string) string {
		var got string
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = net.JoinHostPort(peer, "1234")
		req.Header.Set("X-Forwarded-Host", "docked.example.com")
		req.Header.Set("X-Forwarded-Proto", "https")
		RealIPFrom([]*net.IPNet{own})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("X-Forwarded-Proto") + "://" + r.Header.Get("X-Forwarded-Host")
		})).ServeHTTP(httptest.NewRecorder(), req)
		return got
	}
	for peer, want := range map[string]string{
		"198.51.100.9": "://", // a visitor
		"203.0.113.7":  "https://docked.example.com",
		"172.18.0.2":   "https://docked.example.com",
		"100.64.1.2":   "https://docked.example.com",
		"::1":          "https://docked.example.com",
	} {
		if got := serve(peer); got != want {
			t.Errorf("from %s the address is %s, want %s", peer, got, want)
		}
	}
}
