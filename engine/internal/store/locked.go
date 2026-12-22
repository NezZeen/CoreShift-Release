package store

// IsLocked reports a subscription whose provider keeps its settings
// hidden: it was added by an encrypted link or came encrypted (Sealed), or
// its last response said hide-settings. For such a subscription the
// engine never gives out the link or the servers' parameters, and refuses
// to copy, export or edit them (service: lockedAction).
func (sub *Subscription) IsLocked() bool { return sub.Sealed || sub.HideSettings }

// NodeLocked reports whether the server with fingerprint fp belongs to a
// locked subscription.
func (s *Store) NodeLocked(fp string) bool {
	for _, sub := range s.Subscriptions() {
		if !sub.IsLocked() {
			continue
		}
		for _, f := range sub.Fingerprints() {
			if f == fp {
				return true
			}
		}
	}
	return false
}
