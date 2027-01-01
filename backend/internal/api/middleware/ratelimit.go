package middleware

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dockedapp/backend/internal/config"
	"github.com/dockedapp/backend/internal/limit"
)

// RateLimiter allows each client address a number of requests per window.
type RateLimiter struct{ clients *limit.PerClient }

// NewRateLimiter allows max requests per window per key.
func NewRateLimiter(max int, window time.Duration) *RateLimiter {
	return &RateLimiter{clients: limit.NewPerClient(max, window)}
}

// Allow reports whether key may perform one request now, consuming budget.
func (l *RateLimiter) Allow(key string) bool {
	return l.clients.Take("", limit.Client{Address: key})
}

// AllowRequest does the same for the client of a request.
func (l *RateLimiter) AllowRequest(r *http.Request) bool {
	return l.AllowFrom(limit.WithClient(r.Context(), clientOf(r)), "")
}

// AllowFrom does the same for the client in ctx. op separates operations that
// share this limiter.
func (l *RateLimiter) AllowFrom(ctx context.Context, op string) bool {
	return l.clients.Take(op, limit.ClientFrom(ctx))
}

// AllowAddress counts a request for its address alone, not for the proxy that
// named it, so a flood through a shared proxy does not refuse its other visitors.
func (l *RateLimiter) AllowAddress(r *http.Request) bool {
	return l.Allow(clientOf(r).Address)
}

// clientOf is the client RealIPFrom found, or the peer without it.
func clientOf(r *http.Request) limit.Client {
	if c := limit.ClientFrom(r.Context()); c.Address != "" {
		return c
	}
	return limit.Client{Address: ClientKeyFromRequest(r)}
}

// GraphQLTooManyRequests writes a GraphQL-shaped 429 so urql surfaces it as a
// normal operation error instead of a parse failure.
func GraphQLTooManyRequests(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	w.Write([]byte(`{"errors":[{"message":"too many requests; please slow down"}]}`))
}

// RESTTooManyRequests writes the runner-REST-shaped 429 body (the same
// {"success":false,"error":...} envelope the migrated Node routes produced).
func RESTTooManyRequests(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	w.Write([]byte(`{"success":false,"error":"Too many requests from this IP, please try again later."}`))
}

// RateLimit adapts a RateLimiter to chi middleware, keying on
// ClientKeyFromRequest (the peer address as sanitized by RealIPFrom).
func RateLimit(l *RateLimiter, tooManyRequests func(http.ResponseWriter)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !l.AllowRequest(r) {
				tooManyRequests(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RealIPFrom finds the address a request came from and puts it in RemoteAddr
// and in the request's limit.Client.
//
// The forwarding headers are believed when the peer is in trusted, the list an
// admin configured. likely are networks a proxy usually connects from when
// nothing is configured. Their headers tell clients apart, so an installation
// behind such a proxy keeps working, but anyone in those networks could have
// written them: the peer is kept as Via and has a limit of its own. The headers
// of any other peer are ignored.
//
// X-Forwarded-Host and X-Forwarded-Proto decide the address sign-in providers
// and runners are sent to. They stay from any proxy on a private network, and
// are removed from a visitor on the internet.
func RealIPFrom(trusted []*net.IPNet, likely ...*net.IPNet) func(http.Handler) http.Handler {
	var once, onceHost sync.Once
	nearby := append(config.PrivateNetworks(), &net.IPNet{IP: net.IPv4(100, 64, 0, 0).To4(), Mask: net.CIDRMask(10, 32)}) // Tailscale and such
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			client := limit.Client{Address: ClientKeyFromRequest(r)}
			peer := net.ParseIP(client.Address)
			sure := peer != nil && ipInNetworks(peer, trusted)
			if !sure && peer != nil && !ipInNetworks(peer, nearby) && !ipInNetworks(peer, likely) &&
				(r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Forwarded-Proto") != "") {
				r.Header.Del("X-Forwarded-Host")
				r.Header.Del("X-Forwarded-Proto")
				onceHost.Do(func() {
					slog.Warn("ignored the forwarded host and protocol of a public address; if it is your reverse proxy, add it to TRUSTED_PROXIES",
						"address", client.Address)
				})
			}
			if sure || (peer != nil && ipInNetworks(peer, likely)) {
				if ip := forwardedFor(r); ip != nil {
					if !sure {
						client.Via = client.Address
						once.Do(func() {
							slog.Warn("requests arrive through a proxy that is not in TRUSTED_PROXIES; set it to the proxy's address so each visitor gets separate limits",
								"proxy", client.Via)
						})
					}
					client.Address = ip.String()
					r.RemoteAddr = net.JoinHostPort(client.Address, "0")
				}
			}
			next.ServeHTTP(w, r.WithContext(limit.WithClient(r.Context(), client)))
		})
	}
}

// forwardedFor returns the address the nearest proxy added: the last one, over
// all X-Forwarded-For lines, because everything before it may be invented.
func forwardedFor(r *http.Request) net.IP {
	if xff := strings.Join(r.Header.Values("X-Forwarded-For"), ","); xff != "" {
		return net.ParseIP(strings.TrimSpace(xff[strings.LastIndex(xff, ",")+1:]))
	}
	return net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP")))
}

func ipInNetworks(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// ClientKeyFromRequest derives the rate-limit identity from the peer
// address. X-Forwarded-For is deliberately NOT consulted here: RealIPFrom
// has already folded the trusted-proxy view into RemoteAddr, and anything
// still in the header is client-supplied and spoofable. The port is
// stripped so WS upgrades from one client share a bucket instead of getting
// a fresh key per ephemeral port.
func ClientKeyFromRequest(req *http.Request) string {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		return req.RemoteAddr
	}
	return host
}
