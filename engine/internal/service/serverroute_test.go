package service

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// A run that crashed while connected leaves its route to the server; the
// next one removes it at start, or the old server's address would go past
// a later tunnel. What it cannot read it throws away without touching a
// route.
func TestStartRemovesTheRouteACrashLeft(t *testing.T) {
	dir := t.TempDir()
	crashed := newHarness(t, func(c *Config) { c.DataDir = dir })
	if err := crashed.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	crashed.mu.Lock()
	held := slices.Clone(crashed.routes)
	crashed.mu.Unlock()
	if len(held) != 1 {
		t.Fatalf("routes = %+v", held)
	}
	path := crashed.svc.serverRoutePath()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the held route is not on disk: %v", err)
	}

	// The next run, in the same data directory, before it connects.
	next := newHarness(t, func(c *Config) { c.DataDir = dir })
	next.mu.Lock()
	next.routes = slices.Clone(held)
	next.mu.Unlock()
	next.svc.recoverServerRoute()
	if log := next.log.get(); countOf(log, "route.del "+held[0].IP.String()) != 1 {
		t.Errorf("the left route was not removed: %v", log)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the note stays: %v", err)
	}

	// A damaged note: removed, and no route is touched.
	if err := os.WriteFile(path, []byte(`{"ip":"not an address"`), 0o600); err != nil {
		t.Fatal(err)
	}
	dels := func() int {
		n := 0
		for _, l := range next.log.get() {
			if strings.HasPrefix(l, "route.del") {
				n++
			}
		}
		return n
	}
	before := dels()
	next.svc.recoverServerRoute()
	if dels() != before {
		t.Error("a damaged note removed a route")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the damaged note stays: %v", err)
	}
}
