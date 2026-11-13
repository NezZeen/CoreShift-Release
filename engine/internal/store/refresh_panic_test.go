package store

import (
	"context"
	"testing"
	"time"

	"coreshift/engine/internal/subscription"
)

// A refresh that panics (a parser bug meeting a provider's bad line) must
// not take the background updater, and the service with it, down; nor may
// it leave the fetch lock held for the refreshes after it.
func TestRefreshDueSurvivesAPanic(t *testing.T) {
	f := newFixture(t)
	f.panel.set(subURL, pasted)
	s := f.open(t)
	if _, err := s.Add(context.Background(), AddRequest{URL: subURL}); err != nil {
		t.Fatal(err)
	}
	s.opts.fetch = func(context.Context, string, string, bool) (subscription.Fetched, error) {
		panic("parser bug")
	}
	f.clock.add(13 * time.Hour)
	if n := s.RefreshDue(context.Background()); n != 1 {
		t.Fatalf("tried %d, want 1", n)
	}
	if subs := s.Subscriptions(); len(subs[0].Nodes) != 2 {
		t.Errorf("the nodes of the failed refresh are gone: %d left", len(subs[0].Nodes))
	}

	s.opts.fetch = f.panel.fetch
	done := make(chan struct{})
	go func() { s.RefreshDue(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the next refresh is stuck behind the fetch lock")
	}
}
