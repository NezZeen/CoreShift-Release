package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"coreshift/engine/internal/core"
)

// edited returns the subscription's outbound of server idx for xray with
// the marker added, as an editor would save it.
func edited(t *testing.T, s *Store, subID string, idx int, marker string) (fp, name string, text json.RawMessage) {
	t.Helper()
	sub, _ := s.Subscription(subID)
	n := sub.Nodes[idx]
	base, err := core.Outbound(core.Xray, &n)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(base, &m)
	m["marker"] = marker
	text, _ = json.Marshal(m)
	return n.Fingerprint(), n.Name, text
}

func overrideStore(t *testing.T) (*fixture, *Store, Subscription) {
	f := newFixture(t)
	f.panel.set(subURL, nodeA+"\n"+nodeB)
	s := f.open(t)
	sub, err := s.Add(context.Background(), AddRequest{URL: subURL})
	if err != nil {
		t.Fatal(err)
	}
	return f, s, sub
}

func TestOverrideIsSavedAndPutOnTheNode(t *testing.T) {
	f, s, sub := overrideStore(t)
	fp, name, text := edited(t, s, sub.ID, 0, "mine")
	o, err := s.SetOverride(sub.ID, fp, name, "xray", text)
	if err != nil || o.Core != "xray" || len(o.Base) == 0 || o.Conflict {
		t.Fatalf("set: %v %+v", err, o)
	}
	got, _ := s.Subscription(sub.ID)
	if !strings.Contains(string(got.Nodes[0].Override["xray"]), "mine") || got.Nodes[1].Override != nil {
		t.Errorf("nodes: %v / %v", got.Nodes[0].Override, got.Nodes[1].Override)
	}
	if got.Nodes[0].Fingerprint() != fp {
		t.Error("the edit changed the server's fingerprint")
	}
	// The core now writes the edit, and runs it alone.
	if kinds := core.Compatible(&got.Nodes[0], []core.Kind{core.Xray, core.SingBox}); len(kinds) != 1 || kinds[0] != core.Xray {
		t.Errorf("chain: %v", kinds)
	}
	cfg, err := core.Adapters()[0].Render(&got.Nodes[0], core.Options{})
	if err != nil || !strings.Contains(string(cfg), "mine") {
		t.Errorf("render: %v\n%s", err, cfg)
	}
	// Selected carries it too.
	if _, err := s.Select(sub.ID, fp, name); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := s.Selected(); n.Override["xray"] == nil {
		t.Error("the selected node lost its edit")
	}
	// And it is on disk.
	s2, err := Open(f.path, f.options())
	if err != nil {
		t.Fatal(err)
	}
	again, _ := s2.Subscription(sub.ID)
	if len(again.Overrides) != 1 || again.Nodes[0].Override["xray"] == nil {
		t.Errorf("after reopening: %+v", again.Overrides)
	}
}

func TestOverrideSurvivesRefreshAndIsNoConflictIfUnchanged(t *testing.T) {
	f, s, sub := overrideStore(t)
	fp, name, text := edited(t, s, sub.ID, 0, "mine")
	s.SetOverride(sub.ID, fp, name, "xray", text)
	f.panel.set(subURL, nodeB+"\n"+nodeA) // the order changed
	got, err := s.Refresh(context.Background(), sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Overrides) != 1 || got.Overrides[0].Conflict || got.Overrides[0].Gone {
		t.Fatalf("overrides: %+v", got.Overrides)
	}
	if got.Nodes[0].Override != nil || got.Nodes[1].Override["xray"] == nil {
		t.Errorf("the edit is on the wrong server")
	}
}

func TestOverrideConflictWhenTheServerChanges(t *testing.T) {
	f, s, sub := overrideStore(t)
	fp, name, text := edited(t, s, sub.ID, 0, "mine")
	s.SetOverride(sub.ID, fp, name, "xray", text)
	f.panel.set(subURL, nodeA2+"\n"+nodeB) // Amsterdam: new password and address
	got, err := s.Refresh(context.Background(), sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	o := got.Overrides[0]
	if !o.Conflict || o.Gone {
		t.Fatalf("no conflict: %+v", o)
	}
	// The edit is not thrown away: it still runs.
	if !strings.Contains(string(got.Nodes[0].Override["xray"]), "mine") {
		t.Error("the edit is gone")
	}
	if o.Fingerprint != got.Nodes[0].Fingerprint() {
		t.Error("the edit does not follow the changed server")
	}

	// "Keep mine": the base is the new server, and the conflict is over.
	if err := s.KeepOverride(sub.ID, o.Name, o.Fingerprint, "xray"); err != nil {
		t.Fatal(err)
	}
	kept, _ := s.Subscription(sub.ID)
	if len(kept.Overrides) != 1 || kept.Overrides[0].Conflict || !strings.Contains(string(kept.Overrides[0].Outbound), "mine") {
		t.Errorf("after keep: %+v", kept.Overrides)
	}
	if !strings.Contains(string(kept.Overrides[0].Base), "203.0.113.50") {
		t.Errorf("base is not the new server: %s", kept.Overrides[0].Base)
	}

	// "Take the subscription's": the edit goes.
	f.panel.set(subURL, nodeA+"\n"+nodeB)
	got, _ = s.Refresh(context.Background(), sub.ID)
	if !got.Overrides[0].Conflict {
		t.Fatal("the server changed back and there is no conflict to settle")
	}
	if err := s.ClearOverride(sub.ID, got.Overrides[0].Name, got.Overrides[0].Fingerprint, "xray"); err != nil {
		t.Fatal(err)
	}
	cleared, _ := s.Subscription(sub.ID)
	if len(cleared.Overrides) != 0 || cleared.Nodes[0].Override != nil {
		t.Errorf("after clearing: %+v", cleared.Overrides)
	}
	if err := s.ClearOverride(sub.ID, "Amsterdam", "", "xray"); !errors.Is(err, ErrNoOverride) {
		t.Errorf("clearing twice: %v", err)
	}
}

func TestOverrideOfAServerThatLeft(t *testing.T) {
	f, s, sub := overrideStore(t)
	fp, name, text := edited(t, s, sub.ID, 0, "mine")
	s.SetOverride(sub.ID, fp, name, "xray", text)
	f.panel.set(subURL, nodeB)
	got, _ := s.Refresh(context.Background(), sub.ID)
	if len(got.Overrides) != 1 || !got.Overrides[0].Gone {
		t.Fatalf("overrides: %+v", got.Overrides)
	}
	if got.Nodes[0].Override != nil {
		t.Error("the edit of a lost server is on another")
	}
	// It comes back with the server.
	f.panel.set(subURL, nodeA+"\n"+nodeB)
	got, _ = s.Refresh(context.Background(), sub.ID)
	if got.Overrides[0].Gone || got.Nodes[0].Override["xray"] == nil {
		t.Errorf("not back: %+v", got.Overrides)
	}
	// And can be deleted once it left.
	f.panel.set(subURL, nodeB)
	got, _ = s.Refresh(context.Background(), sub.ID)
	if err := s.ClearOverride(sub.ID, got.Overrides[0].Name, got.Overrides[0].Fingerprint, "xray"); err != nil {
		t.Fatal(err)
	}
}

func TestOverrideEqualToSubscriptionIsNoOverride(t *testing.T) {
	_, s, sub := overrideStore(t)
	n := sub.Nodes[0]
	base, _ := core.Outbound(core.Xray, &n)
	if o, err := s.SetOverride(sub.ID, n.Fingerprint(), n.Name, "xray", base); err != nil || o.Core != "" {
		t.Fatalf("%v %+v", err, o)
	}
	if got, _ := s.Subscription(sub.ID); len(got.Overrides) != 0 {
		t.Errorf("saved: %+v", got.Overrides)
	}
	if _, err := s.SetOverride(sub.ID, n.Fingerprint(), n.Name, "mihomo", base); err == nil {
		t.Error("mihomo took an edit")
	}
}
