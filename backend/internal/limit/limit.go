// Package limit counts attempts in a fixed amount of memory, so requests with
// invented names or addresses can neither use up memory, nor push out the count
// of someone else, nor fill a table until nobody is let in.
package limit

import (
	"context"
	"hash/maphash"
	"net"
	"sync"
	"time"
)

const slotCount = 1 << 14

type slot struct {
	count int
	reset int64 // unix nanoseconds
}

// Counter allows a number of attempts per key in each window. Keys share a
// fixed set of slots; a secret seed decides which, so nobody can aim at the
// slot of another key.
type Counter struct {
	mu     sync.Mutex
	seed   maphash.Seed
	limit  int
	window time.Duration
	slots  [slotCount]slot
}

func NewCounter(limit int, window time.Duration) *Counter {
	return &Counter{seed: maphash.MakeSeed(), limit: limit, window: window}
}

func (c *Counter) slot(key string) *slot {
	return &c.slots[maphash.String(c.seed, key)%slotCount]
}

// Take uses one attempt and reports whether there was one left. Take it before
// the work it guards, so attempts made at the same time all count.
func (c *Counter) Take(key string) bool {
	now := time.Now().UnixNano()
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.slot(key)
	if now >= s.reset {
		*s = slot{reset: now + int64(c.window)}
	}
	if s.count >= c.limit {
		return false
	}
	s.count++
	return true
}

// Count is how many attempts a key has used in this window.
func (c *Counter) Count(key string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.slot(key); time.Now().UnixNano() < s.reset {
		return s.count
	}
	return 0
}

// Refund gives back one attempt that turned out not to count.
func (c *Counter) Refund(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.slot(key); s.count > 0 {
		s.count--
	}
}

// Client is where a request came from. Via is set when Address is what an
// unconfigured proxy claims; it then holds the address that really connected.
type Client struct{ Address, Via string }

type clientKey struct{}

func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

func ClientFrom(ctx context.Context) Client {
	c, _ := ctx.Value(clientKey{}).(Client)
	return c
}

// Network returns the key for an address. One IPv6 customer has a whole /64, so
// that counts as one address.
func Network(address string) string {
	ip := net.ParseIP(address)
	if ip == nil || ip.To4() != nil {
		return address
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// viaFactor is how many times the limit of one address all addresses named by
// one unconfigured proxy may use together. It keeps such an installation
// working while invented addresses still run into a limit.
const viaFactor = 10

// PerClient is a Counter per client address.
type PerClient struct{ own, via *Counter }

func NewPerClient(limit int, window time.Duration) *PerClient {
	return &PerClient{own: NewCounter(limit, window), via: NewCounter(limit*viaFactor, window)}
}

// Take uses one attempt of a client. scope separates different operations.
func (p *PerClient) Take(scope string, c Client) bool {
	own := scope + "|" + Network(c.Address)
	if !p.own.Take(own) {
		return false
	}
	if c.Via != "" && !p.via.Take(scope+"|"+Network(c.Via)) {
		p.own.Refund(own)
		return false
	}
	return true
}

func (p *PerClient) Refund(scope string, c Client) {
	p.own.Refund(scope + "|" + Network(c.Address))
	if c.Via != "" {
		p.via.Refund(scope + "|" + Network(c.Via))
	}
}
