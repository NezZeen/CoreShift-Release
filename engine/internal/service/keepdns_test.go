package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// keeperGuard is a DNS guard the system may undo (Linux without
// systemd-resolved): the service asks it to put the redirect back.
type keeperGuard struct {
	*fakeGuard
	mu    sync.Mutex
	keeps int
	err   error
}

func (g *keeperGuard) Keep(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.keeps++
	return g.err
}

func (g *keeperGuard) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.keeps
}

// While connected through the TUN layer, a DNS redirect the system may
// undo is put back again and again, and a failure to is said; after the
// disconnect it is left alone, or the system's own DNS would be taken over
// again.
func TestDNSRedirectIsKeptWhileConnected(t *testing.T) {
	var g *keeperGuard
	h := newHarness(t, func(c *Config) {
		g = &keeperGuard{fakeGuard: c.guard.(*fakeGuard)}
		c.guard = g
		c.keepDNSEvery = 20 * time.Millisecond
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for g.count() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("kept %d times", g.count())
		}
		time.Sleep(10 * time.Millisecond)
	}

	g.mu.Lock()
	g.err = errors.New("resolv.conf is read-only")
	g.mu.Unlock()
	for e := waitEvent(t, h.events, "dns"); e.Code != "dns.keep_failed"; e = waitEvent(t, h.events, "dns") {
	}

	h.svc.Disconnect()
	after := g.count()
	time.Sleep(150 * time.Millisecond)
	if n := g.count(); n != after {
		t.Errorf("kept %d more times after the disconnect", n-after)
	}
}
