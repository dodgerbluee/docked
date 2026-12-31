package limit

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestJunkNeitherResetsNorFillsTheTable(t *testing.T) {
	c := NewCounter(5, time.Hour)
	for range 5 {
		c.Take("victim")
	}
	for i := range 20000 {
		c.Take(fmt.Sprint("junk", i))
	}
	if c.Take("victim") {
		t.Error("junk keys reset the count of another key")
	}
	refused := 0
	for i := range 200 {
		if !c.Take(fmt.Sprint("newcomer", i)) {
			refused++
		}
	}
	if refused > 20 {
		t.Errorf("%d of 200 new keys were refused after the junk", refused)
	}
}

func TestAttemptsAtTheSameTimeAllCount(t *testing.T) {
	c := NewCounter(20, time.Hour)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 300 {
		wg.Go(func() {
			if c.Take("one") {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	if allowed.Load() != 20 {
		t.Errorf("%d attempts were allowed, want 20", allowed.Load())
	}
}

func TestInventedAddressesShareTheLimitOfTheirPeer(t *testing.T) {
	p := NewPerClient(3, time.Hour)
	allowed := 0
	for i := range 500 {
		if p.Take("", Client{Address: fmt.Sprintf("203.0.%d.%d", i/250, i%250), Via: "172.17.0.1"}) {
			allowed++
		}
	}
	if allowed != 3*viaFactor {
		t.Errorf("%d attempts were allowed, want %d", allowed, 3*viaFactor)
	}
	if !p.Take("", Client{Address: "198.51.100.7"}) {
		t.Error("another peer was refused too")
	}
}

func TestOneNetworkIsOneAddress(t *testing.T) {
	if Network("2001:db8:1:2:3::4") != Network("2001:db8:1:2:ffff::1") {
		t.Error("two addresses of one /64 differ")
	}
	if Network("2001:db8:1:2::1") == Network("2001:db8:1:3::1") || Network("192.0.2.1") == Network("192.0.2.2") {
		t.Error("different networks are the same")
	}
}
