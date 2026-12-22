package store

import (
	"context"
	"os"
	"testing"
)

const withRouting = `{"remarks":"S","routing":{"domainStrategy":"IPIfNonMatch","rules":[{"type":"field","domain":["domain:site.example"],"outboundTag":"direct"}]},"outbounds":[{"tag":"proxy","protocol":"vless","settings":{"address":"a.example","port":443,"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}},{"tag":"direct","protocol":"freedom"}]}`

const withoutRouting = `{"remarks":"S","outbounds":[{"tag":"proxy","protocol":"vless","settings":{"address":"a.example","port":443,"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}}]}`

func TestProviderRoutingKeptAcrossRefreshesAndSwitch(t *testing.T) {
	f := newFixture(t)
	s := f.open(t)
	ctx := context.Background()
	f.panel.set(subURL, withRouting)
	sub, err := s.Add(ctx, AddRequest{URL: subURL})
	if err != nil {
		t.Fatal(err)
	}
	if sub.Provider == nil || len(sub.Provider.Rules) != 1 || sub.ProviderOff {
		t.Fatalf("provider %+v, off %v", sub.Provider, sub.ProviderOff)
	}
	off := false
	if sub, err = s.Edit(ctx, sub.ID, Edit{ProviderRouting: &off}); err != nil || !sub.ProviderOff {
		t.Fatalf("%v, off %v", err, sub.ProviderOff)
	}
	// The switch is the user's: a refresh keeps it, and takes the panel's new rules.
	f.panel.set(subURL, withRouting)
	if sub, err = s.Refresh(ctx, sub.ID); err != nil || !sub.ProviderOff || sub.Provider == nil {
		t.Fatalf("after a refresh: %v, off %v, %+v", err, sub.ProviderOff, sub.Provider)
	}
	// A panel that drops its routing takes it from the subscription.
	f.panel.set(subURL, withoutRouting)
	if sub, err = s.Refresh(ctx, sub.ID); err != nil || sub.Provider != nil {
		t.Fatalf("after the panel dropped it: %v, %+v", err, sub.Provider)
	}
	// And it is stored and read back.
	f.panel.set(subURL, withRouting)
	if _, err = s.Refresh(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	again, err := Open(f.path, f.options())
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Subscription(sub.ID); !ok || got.Provider == nil || got.Provider.Strategy != "ipifnonmatch" || !got.ProviderOff {
		t.Errorf("reopened: %+v", got)
	}
	if b, _ := os.ReadFile(f.path); len(b) == 0 {
		t.Error("nothing stored")
	}
}
