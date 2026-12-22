package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"filippo.io/age"

	"coreshift/engine/internal/linkkey"
)

func lockedKey(t *testing.T) (recipient string) {
	t.Helper()
	x, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	linkkey.SetForTest(t, x.String())
	return x.Recipient().String()
}

func TestAddByCryptLinkLocksForGood(t *testing.T) {
	rc := lockedKey(t)
	f := newFixture(t)
	f.panel.set(subURL, nodeA+"\n"+nodeB)
	s := f.open(t)

	link, err := linkkey.MakeLink(subURL, rc)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.Add(context.Background(), AddRequest{URL: link})
	if err != nil {
		t.Fatal(err)
	}
	if !sub.Sealed || !sub.IsLocked() || sub.URL != subURL || len(sub.Nodes) != 2 {
		t.Fatalf("sub = sealed %v url %q nodes %d", sub.Sealed, sub.URL, len(sub.Nodes))
	}
	if !s.NodeLocked(sub.Nodes[0].Fingerprint()) {
		t.Error("a server of the locked subscription is not locked")
	}
	// The same link again, and the plain URL, are the same subscription.
	if _, err := s.Add(context.Background(), AddRequest{URL: link}); !errors.Is(err, ErrExists) {
		t.Errorf("the link again: %v", err)
	}
	if _, err := s.Add(context.Background(), AddRequest{URL: subURL}); !errors.Is(err, ErrExists) {
		t.Errorf("the plain URL: %v", err)
	}

	// Refreshing does not unlock it, however the panel answers.
	f.panel.hide = true
	if got, err := s.Refresh(context.Background(), sub.ID); err != nil || !got.Sealed || !got.HideSettings {
		t.Fatalf("refresh: %v %+v", err, got)
	}
	f.panel.hide = false
	got, err := s.Refresh(context.Background(), sub.ID)
	if err != nil || !got.Sealed || got.HideSettings || !got.IsLocked() {
		t.Errorf("refresh without hide: %v sealed=%v hide=%v", err, got.Sealed, got.HideSettings)
	}

	// It is on disk, and survives a restart.
	s2, err := Open(f.path, f.options())
	if err != nil {
		t.Fatal(err)
	}
	if again, ok := s2.Subscription(sub.ID); !ok || !again.Sealed {
		t.Errorf("after reopening: %+v", again.Sealed)
	}
}

func TestCryptLinkErrorsNeverShowTheLink(t *testing.T) {
	f := newFixture(t)
	s := f.open(t)
	// A build without a key.
	other, _ := age.GenerateX25519Identity()
	link, _ := linkkey.MakeLink(subURL, other.Recipient().String())
	_, err := s.Add(context.Background(), AddRequest{URL: link})
	if !errors.Is(err, linkkey.ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	// A key that is not the link's.
	lockedKey(t)
	_, err = s.Add(context.Background(), AddRequest{URL: link})
	if !errors.Is(err, linkkey.ErrWrongKey) {
		t.Errorf("wrong key: %v", err)
	}
	for _, e := range []error{err} {
		if strings.Contains(e.Error(), link[len(linkkey.LinkPrefix):][:20]) || strings.Contains(e.Error(), "SECRET") {
			t.Errorf("error shows the link: %v", e)
		}
	}
	if len(s.Subscriptions()) != 0 {
		t.Error("a subscription was added")
	}
}

func TestHideSettingsFollowsEveryRefresh(t *testing.T) {
	f := newFixture(t)
	f.panel.set(subURL, nodeA)
	s := f.open(t)
	f.panel.hide = true
	sub, err := s.Add(context.Background(), AddRequest{URL: subURL})
	if err != nil || !sub.HideSettings || sub.Sealed || !sub.IsLocked() {
		t.Fatalf("add: %v hide=%v sealed=%v", err, sub.HideSettings, sub.Sealed)
	}
	f.panel.hide = false
	got, err := s.Refresh(context.Background(), sub.ID)
	if err != nil || got.IsLocked() {
		t.Errorf("hide-settings went, still locked: %v %v", err, got.IsLocked())
	}
	f.panel.hide = true
	if got, _ := s.Refresh(context.Background(), sub.ID); !got.IsLocked() {
		t.Error("hide-settings came back, not locked")
	}
	// A failed refresh changes nothing.
	f.panel.fail = errors.New("fetch subscription: down")
	if got, _ := s.Refresh(context.Background(), sub.ID); !got.HideSettings {
		t.Error("a failed refresh unlocked it")
	}
}

func TestEncryptedBodyLocksForGood(t *testing.T) {
	f := newFixture(t)
	f.panel.set(subURL, nodeA)
	f.panel.sealed = true
	s := f.open(t)
	sub, err := s.Add(context.Background(), AddRequest{URL: subURL})
	if err != nil || !sub.Sealed {
		t.Fatalf("add: %v %v", err, sub.Sealed)
	}
	f.panel.sealed = false
	got, _ := s.Refresh(context.Background(), sub.ID)
	if !got.Sealed {
		t.Error("a plain answer unlocked an encrypted subscription")
	}
}

func TestLockedPasteIsNotMergedIntoOpenOne(t *testing.T) {
	rc := lockedKey(t)
	f := newFixture(t)
	s := f.open(t)
	if _, err := s.Add(context.Background(), AddRequest{Content: nodeA}); err != nil {
		t.Fatal(err)
	}
	enc, err := linkkey.Encrypt([]byte(nodeB), rc, true)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.Add(context.Background(), AddRequest{Content: string(enc)})
	if err != nil || !sub.Sealed || len(s.Subscriptions()) != 2 {
		t.Fatalf("armored paste: %v sealed=%v subs=%d", err, sub.Sealed, len(s.Subscriptions()))
	}
	// And an open paste does not join the locked one.
	if _, err := s.Add(context.Background(), AddRequest{Content: nodeA2}); err != nil {
		t.Fatal(err)
	}
	for _, x := range s.Subscriptions() {
		if x.Sealed && len(x.Nodes) != 1 {
			t.Errorf("the locked list has %d servers", len(x.Nodes))
		}
	}
}
