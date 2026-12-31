package registry

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// Bound reuse outside inventory scans. Scans require their own observations.
const DigestCacheTTL = 5 * time.Minute

type scanKey struct{}

// scanLookups bounds how many registry lookups one scan runs at once. Every
// scan asks about every image, so doing it one at a time made a scan as slow as
// the sum of all registry round trips.
const scanLookups = 8

// scan is the state shared by one fleet scan: its freshness boundary, and one
// lookup per image. Misses and failures are shared too - they never reach the
// digest cache, so each container of an unresolvable image used to pay for (and
// send) its own request.
type scan struct {
	start time.Time
	slots chan struct{}
	mu    sync.Mutex
	calls map[string]*scanCall
}

type scanCall struct {
	done   chan struct{}
	result *DigestResult
	err    error
}

// BeginScan gives a fleet scan a freshness boundary without clearing other
// users' cache entries or resetting Docker Hub's access-denied backoff.
func BeginScan(ctx context.Context) context.Context {
	return context.WithValue(ctx, scanKey{}, &scan{
		start: time.Now(),
		slots: make(chan struct{}, scanLookups),
		calls: make(map[string]*scanCall),
	})
}

func scanFrom(ctx context.Context) *scan {
	s, _ := ctx.Value(scanKey{}).(*scan)
	return s
}

// lookup runs fn once per key and hands every caller its own copy.
func (s *scan) lookup(ctx context.Context, key string, fn func() (*DigestResult, error)) (*DigestResult, error) {
	s.mu.Lock()
	call, shared := s.calls[key]
	if !shared {
		call = &scanCall{done: make(chan struct{}), err: errors.New("registry lookup aborted")}
		s.calls[key] = call
	}
	s.mu.Unlock()

	if shared {
		select {
		case <-call.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		func() {
			defer close(call.done)
			select {
			case s.slots <- struct{}{}:
				defer func() { <-s.slots }()
				call.result, call.err = fn()
			case <-ctx.Done():
				call.err = ctx.Err()
			}
		}()
	}
	if call.result == nil {
		return nil, call.err
	}
	out := *call.result
	return &out, call.err
}

// Cache size bounds. Entries used to be removed only when their exact key was
// read back after expiry, so a key that is never looked up again is pinned
// forever and the map grows with every image the fleet has ever run.
const (
	// sweepThreshold is the point at which a write also drops expired entries.
	sweepThreshold = 1024
	// maxEntries is the hard cap enforced after a sweep.
	maxEntries = 4096
)

type cacheEntry struct {
	storedAt  time.Time
	result    *DigestResult
	expiresAt time.Time
}

// DigestCache is the shared TTL cache used by every provider (Node shares a
// single module-level digestCache across providers).
type DigestCache struct {
	mu    sync.Mutex
	ttl   time.Duration
	items map[string]cacheEntry
}

func NewDigestCache(ttl time.Duration) *DigestCache {
	if ttl <= 0 {
		ttl = DigestCacheTTL
	}
	return &DigestCache{ttl: ttl, items: make(map[string]cacheEntry)}
}

func (c *DigestCache) Get(key string) (*DigestResult, bool) {
	return c.get(context.Background(), key)
}

func (c *DigestCache) get(ctx context.Context, key string) (*DigestResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.items[key]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expiresAt) {
		delete(c.items, key)
		return nil, false
	}
	if s := scanFrom(ctx); s != nil && entry.result != nil && entry.storedAt.Before(s.start) {
		return nil, false
	}
	return entry.result, true
}

func (c *DigestCache) Set(key string, result *DigestResult) {
	c.setTTL(key, result, c.ttl)
}
func (c *DigestCache) setTTL(key string, result *DigestResult, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.items[key] = cacheEntry{result: result, storedAt: now, expiresAt: now.Add(ttl)}
	if len(c.items) >= sweepThreshold {
		c.sweepLocked(time.Now())
	}
}

// sweepLocked drops expired entries, then the entries that expire soonest if
// the map is still over the cap. Those are the oldest writes, so they are the
// closest to useless. Caller must hold c.mu.
func (c *DigestCache) sweepLocked(now time.Time) {
	for k, e := range c.items {
		if now.After(e.expiresAt) {
			delete(c.items, k)
		}
	}
	if len(c.items) <= maxEntries {
		return
	}
	expiry := make([]time.Time, 0, len(c.items))
	for _, e := range c.items {
		expiry = append(expiry, e.expiresAt)
	}
	sort.Slice(expiry, func(i, j int) bool { return expiry[i].Before(expiry[j]) })
	cutoff := expiry[len(expiry)-maxEntries]
	for k, e := range c.items {
		if !e.expiresAt.After(cutoff) {
			delete(c.items, k)
		}
	}
}

// Size reports the live entry count for debug introspection.
func (c *DigestCache) Size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

func (c *DigestCache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, key)
}

func (c *DigestCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = make(map[string]cacheEntry)
}
