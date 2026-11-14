package service

import (
	"sync"
	"time"

	"coreshift/engine/internal/msg"
)

// verboseKeep is how long the verbose journal stays on. It names every site
// the device opens and is turned on to look into one problem; left on and
// forgotten, it would keep that history for as long as CoreShift runs.
const verboseKeep = time.Hour

// verboseWatch turns the verbose journal off when its time is up.
type verboseWatch struct {
	mu    sync.Mutex
	timer *time.Timer
}

// watchVerbose sets the moment the verbose journal goes off by what the
// settings say now: called when the service starts and whenever they change.
func (s *Service) watchVerbose() {
	st := s.cfg.Store
	if st == nil {
		return
	}
	w := &s.verboseOff
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
	set := st.Settings()
	if !set.Log.Verbose {
		return
	}
	if set.Log.VerboseSince.IsZero() {
		// On since before the time was kept (0.9.3 turned it on for
		// everyone): saving stamps it with now, and the change comes back
		// here with the time to count from.
		_, _ = st.SetSettings(set)
		return
	}
	left := time.Until(set.Log.VerboseSince.Add(s.cfg.verboseKeep))
	if left <= 0 {
		go s.verboseExpired()
		return
	}
	w.mu.Lock()
	w.timer = time.AfterFunc(left, s.verboseExpired)
	w.mu.Unlock()
}

// verboseExpired turns the verbose journal off and says so in the journal,
// unless the user turned it off, or on again, meanwhile.
func (s *Service) verboseExpired() {
	st := s.cfg.Store
	set := st.Settings()
	if !set.Log.Verbose || time.Until(set.Log.VerboseSince.Add(s.cfg.verboseKeep)) > 0 {
		return
	}
	set.Log.Verbose = false
	if _, err := st.SetSettings(set); err != nil {
		return
	}
	s.LogActionMsg("служба", msg.New("journal.verbose_off"))
}
