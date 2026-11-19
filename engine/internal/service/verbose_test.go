package service

import (
	"path/filepath"
	"testing"
	"time"

	"coreshift/engine/internal/store"
)

func verboseHarness(t *testing.T, keep time.Duration, verbose bool) (*harness, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "store.json"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if verbose {
		set := st.Settings()
		set.Log.Verbose = true
		if _, err := st.SetSettings(set); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, func(c *Config) {
		c.Store = st
		c.verboseKeep = keep
	})
	return h, st
}

// The verbose journal names every site the device opens: turned on and
// forgotten, it goes off by itself when its time is up, the journal says
// so, and the app hears of the settings.
func TestVerboseJournalGoesOffByItself(t *testing.T) {
	h, st := verboseHarness(t, 300*time.Millisecond, false)
	events, unsubscribe := h.svc.Subscribe(false)
	defer unsubscribe()
	set := st.Settings()
	set.Log.Verbose = true
	if _, err := st.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	if !h.svc.LogVerbose() {
		t.Fatal("the service did not take the verbose journal")
	}
	e := waitEvent(t, events, "action")
	if e.Code != "journal.verbose_off" || e.Line == "" || e.Source == "" {
		t.Errorf("event = %+v", e)
	}
	if got := st.Settings().Log; got.Verbose || !got.VerboseSince.IsZero() {
		t.Errorf("settings = %+v: verbose must be off", got)
	}
	if h.svc.LogVerbose() {
		t.Error("the service still keeps the verbose journal")
	}
}

// One left on by an earlier version, with no time kept, or by a service
// that was not running when its hour ended, goes off too.
func TestVerboseJournalLeftOnGoesOff(t *testing.T) {
	h, st := verboseHarness(t, 300*time.Millisecond, true)
	deadline := time.Now().Add(10 * time.Second)
	for st.Settings().Log.Verbose {
		if time.Now().After(deadline) {
			t.Fatal("the verbose journal stayed on")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The service hears of the saved settings a moment after the store has
	// them.
	for h.svc.LogVerbose() {
		if time.Now().After(deadline) {
			t.Fatal("the service still keeps the verbose journal")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Turned off by the user before its time, nothing is said; turned on again,
// the hour starts over.
func TestVerboseJournalTurnedOffByHand(t *testing.T) {
	h, st := verboseHarness(t, 400*time.Millisecond, false)
	events, unsubscribe := h.svc.Subscribe(false)
	defer unsubscribe()
	turn := func(on bool) {
		t.Helper()
		set := st.Settings()
		set.Log.Verbose = on
		if _, err := st.SetSettings(set); err != nil {
			t.Fatal(err)
		}
	}
	turn(true)
	time.Sleep(250 * time.Millisecond)
	turn(false)
	turn(true) // 250 ms into the first run: a timer left from it would fire in 150 ms
	time.Sleep(250 * time.Millisecond)
	if !st.Settings().Log.Verbose || !h.svc.LogVerbose() {
		t.Fatal("turned on again, it went off on the first run's time")
	}
	for {
		select {
		case e := <-events:
			if e.Kind == "action" {
				if e.Code != "journal.verbose_off" {
					t.Errorf("event = %+v", e)
				}
				if st.Settings().Log.Verbose {
					t.Error("said off, still on")
				}
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatal("it never went off")
		}
	}
}
