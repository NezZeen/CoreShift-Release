package store

import (
	"path/filepath"
	"testing"
	"time"
)

// When the verbose journal was turned on is kept by the store: stamped as it
// goes on, kept while it stays on whatever the caller sends, gone with it.
func TestVerboseJournalRemembersWhenItWasTurnedOn(t *testing.T) {
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	st, err := Open(filepath.Join(t.TempDir(), "store.json"), Options{now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	set := st.Settings()
	if set.Log.Verbose || !set.Log.VerboseSince.IsZero() {
		t.Fatalf("fresh settings = %+v", set.Log)
	}
	set.Log.Verbose = true
	saved, err := st.SetSettings(set)
	if err != nil || !saved.Log.VerboseSince.Equal(now) {
		t.Fatalf("turned on: since = %v, %v; want %v", saved.Log.VerboseSince, err, now)
	}
	// Saved again an hour later, by an app that sends its own idea of the
	// time or none: the first moment stays.
	first := now
	now = now.Add(time.Hour)
	for _, sent := range []time.Time{{}, now, saved.Log.VerboseSince} {
		set = st.Settings()
		set.Log.VerboseSince = sent
		set.IPv6 = !set.IPv6
		if saved, err = st.SetSettings(set); err != nil || !saved.Log.VerboseSince.Equal(first) {
			t.Fatalf("saved again with %v: since = %v, %v; want %v", sent, saved.Log.VerboseSince, err, first)
		}
	}
	set = st.Settings()
	set.Log.Verbose = false
	if saved, err = st.SetSettings(set); err != nil || !saved.Log.VerboseSince.IsZero() {
		t.Fatalf("turned off: since = %v, %v", saved.Log.VerboseSince, err)
	}
	// On again: counted from the new moment.
	set.Log.Verbose = true
	if saved, err = st.SetSettings(set); err != nil || !saved.Log.VerboseSince.Equal(now) {
		t.Fatalf("turned on again: since = %v, %v; want %v", saved.Log.VerboseSince, err, now)
	}
	if got := st.Settings().Log.VerboseSince; !got.Equal(now) {
		t.Errorf("the store keeps %v", got)
	}
}
