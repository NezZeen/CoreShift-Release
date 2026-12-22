package service

import (
	"errors"
	"net/http"

	"coreshift/engine/internal/store"
)

// A locked subscription (store.Subscription.IsLocked) belongs to a provider
// that keeps its settings hidden: a coreshift://crypt/ link, an encrypted
// body, or hide-settings. The engine, not only the app's buttons, holds the
// line: no response carries the link or a server's parameters, and what
// would copy, export or edit them answers 403.

// ErrLocked is what a forbidden action on a locked subscription answers.
var ErrLocked = errors.New("the provider keeps this subscription's settings hidden: its link and servers cannot be shown, copied, exported or edited")

// lockedError stands for the text of a failed test of a locked server:
// the cores' own messages name the address they could not reach.
const lockedError = "the test failed"

func writeLocked(w http.ResponseWriter) { writeError(w, http.StatusForbidden, ErrLocked) }

// subLocked reports whether subscription id is locked.
func (s *Service) subLocked(id string) bool {
	st := s.Store()
	if st == nil {
		return false
	}
	sub, ok := st.Subscription(id)
	return ok && sub.IsLocked()
}

// lastNodeLocked reports whether the server connected to is in a locked
// subscription. s.mu must not be held.
func (s *Service) lastNodeLocked() bool {
	st := s.Store()
	if st == nil {
		return false
	}
	s.mu.Lock()
	n, has := s.lastNode, s.hasLast
	s.mu.Unlock()
	return has && st.NodeLocked(n.Fingerprint())
}

// refuseLocked answers 403 and reports true when subscription id is locked.
// Every endpoint that would give out or change a server's parameters starts
// with it: the link (GET .../url), the edit of the link, and the JSON
// editor of a server (GET/PUT/DELETE /v1/servers/{id}/config, part B of the
// plan), which must refuse a locked subscription's servers the same way.
func (a *api) refuseLocked(w http.ResponseWriter, st *store.Store, id string) bool {
	if sub, ok := st.Subscription(id); ok && sub.IsLocked() {
		writeLocked(w)
		return true
	}
	return false
}
