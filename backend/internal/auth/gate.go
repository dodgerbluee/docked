package auth

import (
	"context"
	"sync"
	"time"
)

// A gate bounds how many attempts are in progress, in all and per key, so
// attempts that wait cannot pile up until the server runs out of memory.
type gate struct {
	mu          sync.Mutex
	inside      map[string]int
	total       int
	max, perKey int
}

func newGate(max, perKey int) *gate {
	return &gate{inside: map[string]int{}, max: max, perKey: perKey}
}

// enter reports whether there is room. leave must be called afterwards.
func (g *gate) enter(key string) (leave func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.total >= g.max || g.inside[key] >= g.perKey {
		return nil, false
	}
	g.total++
	g.inside[key]++
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.total--
		if g.inside[key]--; g.inside[key] == 0 {
			delete(g.inside, key)
		}
	}, true
}

// pause waits, but not longer than the client does.
func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ErrBusy
	case <-timer.C:
		return nil
	}
}
