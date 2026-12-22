package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/node"
)

// Override is the user's own JSON for the outbound of one server of a
// subscription, for one core (Xray or sing-box). It is kept apart from the
// nodes, which every refresh replaces, and put back on them
// (reconcile): the node carries it as node.Node.Override and the cores
// write it instead of the outbound they would make.
//
// The server is known by its name in the subscription: a panel edits a
// node's address or keys now and then, which changes its fingerprint, and
// the name is what its owner sees as the same server. The fingerprint
// is kept as well, to tell servers of one name apart and to follow a
// server the panel renamed.
type Override struct {
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Core        string `json:"core"`
	// Outbound is the user's outbound; Base is what the core made of the
	// node when the user took it (or last kept theirs against a changed
	// node), as JSON.
	Outbound json.RawMessage `json:"outbound"`
	Base     json.RawMessage `json:"base"`
	// Conflict: the node, as the subscription gives it now, makes another
	// outbound than Base: the panel changed the server after the edit.
	// The edit is used all the same until the user chooses (KeepOverride,
	// ClearOverride). Gone: the subscription no longer has the server.
	// Both are worked out anew by every change of the store.
	Conflict bool `json:"conflict,omitempty"`
	Gone     bool `json:"gone,omitempty"`
}

// maxOverrides bounds the edits of one subscription, so that requests
// cannot grow the file without end.
const maxOverrides = 500

// maxOverrideBytes bounds one outbound.
const maxOverrideBytes = 256 << 10

// ErrNoOverride means the server has no edit of its own for that core.
var ErrNoOverride = errors.New("this server has no changes of its own for that core")

// Overrides returns the edits of subscription id.
func (s *Store) Overrides(id string) []Override {
	sub, ok := s.Subscription(id)
	if !ok {
		return nil
	}
	return slices.Clone(sub.Overrides)
}

// OverrideOf returns the edit of server name (fingerprint fp) for core k.
func (s *Store) OverrideOf(id, name, fp, k string) (Override, bool) {
	sub, ok := s.Subscription(id)
	if !ok {
		return Override{}, false
	}
	if i := overrideIndex(sub.Overrides, name, fp, k); i >= 0 {
		return sub.Overrides[i], true
	}
	return Override{}, false
}

func overrideIndex(list []Override, name, fp, k string) int {
	best := -1
	for i, o := range list {
		if o.Core != k || o.Name != name {
			continue
		}
		if o.Fingerprint == fp {
			return i
		}
		if best < 0 {
			best = i
		}
	}
	return best
}

// SetOverride saves outbound (already checked) as the edit of the node with
// fingerprint fp and name for core k. An outbound the same as the one the
// subscription gives is no edit: it removes the edit.
func (s *Store) SetOverride(subID, fp, name, k string, outbound json.RawMessage) (Override, error) {
	if len(outbound) > maxOverrideBytes {
		return Override{}, errors.New("the outbound is too long")
	}
	var res Override
	err := s.modify(Change{What: "subscription-updated", ID: subID}, func(d *fileData) error {
		i := s.index(subID)
		if i < 0 {
			return ErrNotFound
		}
		sub := &d.Subscriptions[i]
		n, ok := findNode(sub, fp, name)
		if !ok {
			return fmt.Errorf("subscription has no node %s", fp)
		}
		base, err := core.Outbound(core.Kind(k), &n)
		if err != nil {
			return err
		}
		sub.Overrides = slices.Clone(sub.Overrides)
		at := overrideIndex(sub.Overrides, n.Name, n.Fingerprint(), k)
		if core.SameOutbound(base, outbound) {
			if at >= 0 {
				sub.Overrides = slices.Delete(sub.Overrides, at, at+1)
			}
			res = Override{}
			return nil
		}
		o := Override{Name: n.Name, Fingerprint: n.Fingerprint(), Core: k, Outbound: slices.Clone(outbound), Base: base}
		switch {
		case at >= 0:
			sub.Overrides[at] = o
		case len(sub.Overrides) >= maxOverrides:
			return errors.New("too many servers with changes of their own")
		default:
			sub.Overrides = append(sub.Overrides, o)
		}
		res = o
		return nil
	})
	return res, err
}

// ClearOverride drops the edit of server name for core k: the server goes
// back to what the subscription gives. It also removes the edit of a
// server the subscription no longer has.
func (s *Store) ClearOverride(subID, name, fp, k string) error {
	return s.modify(Change{What: "subscription-updated", ID: subID}, func(d *fileData) error {
		i := s.index(subID)
		if i < 0 {
			return ErrNotFound
		}
		sub := &d.Subscriptions[i]
		at := overrideIndex(sub.Overrides, name, fp, k)
		if at < 0 {
			return ErrNoOverride
		}
		sub.Overrides = slices.Delete(slices.Clone(sub.Overrides), at, at+1)
		return nil
	})
}

// KeepOverride settles a conflict for the user's edit: the node as the
// subscription gives it now becomes the base the edit is held against.
func (s *Store) KeepOverride(subID, name, fp, k string) error {
	return s.modify(Change{What: "subscription-updated", ID: subID}, func(d *fileData) error {
		i := s.index(subID)
		if i < 0 {
			return ErrNotFound
		}
		sub := &d.Subscriptions[i]
		at := overrideIndex(sub.Overrides, name, fp, k)
		if at < 0 {
			return ErrNoOverride
		}
		o := sub.Overrides[at]
		n, ok := nodeOfOverride(sub, o)
		if !ok {
			return errors.New("the subscription no longer has this server")
		}
		base, err := core.Outbound(core.Kind(k), &n)
		if err != nil {
			return err
		}
		sub.Overrides = slices.Clone(sub.Overrides)
		o.Base, o.Fingerprint, o.Name = base, n.Fingerprint(), n.Name
		if core.SameOutbound(o.Base, o.Outbound) {
			sub.Overrides = slices.Delete(sub.Overrides, at, at+1)
		} else {
			sub.Overrides[at] = o
		}
		return nil
	})
}

// nodeOfOverride finds the node an edit is for: the one of its name with
// its fingerprint, else the one with its fingerprint (renamed by the panel),
// else the one of its name (changed by the panel; the first of several).
func nodeOfOverride(sub *Subscription, o Override) (node.Node, bool) {
	fps := sub.Fingerprints()
	byName, byFP := -1, -1
	for i := range sub.Nodes {
		switch {
		case fps[i] == o.Fingerprint && sub.Nodes[i].Name == o.Name:
			return sub.Nodes[i], true
		case fps[i] == o.Fingerprint && byFP < 0:
			byFP = i
		case sub.Nodes[i].Name == o.Name && byName < 0:
			byName = i
		}
	}
	switch {
	case byFP >= 0:
		return sub.Nodes[byFP], true
	case byName >= 0:
		return sub.Nodes[byName], true
	}
	return node.Node{}, false
}

// reconcile puts sub's edits on its nodes after anything that replaced
// the nodes or the edits, and works out which edits are in conflict with the
// subscription or have lost their server. It makes new slices: the old ones
// are shared with readers.
func reconcile(sub *Subscription) {
	attached := slices.ContainsFunc(sub.Nodes, func(n node.Node) bool { return n.Override != nil })
	if len(sub.Overrides) == 0 && !attached {
		return
	}
	nodes := slices.Clone(sub.Nodes)
	for i := range nodes {
		nodes[i].Override = nil
	}
	sub.Nodes = nodes // Fingerprints are recomputed for the new slice
	ovs := slices.Clone(sub.Overrides)
	for i := range ovs {
		o := &ovs[i]
		o.Conflict, o.Gone = false, false
		n, ok := nodeOfOverride(sub, *o)
		if !ok {
			o.Gone = true
			continue
		}
		at := slices.IndexFunc(nodes, func(c node.Node) bool { return c.Name == n.Name && c.Fingerprint() == n.Fingerprint() })
		if at < 0 {
			o.Gone = true
			continue
		}
		o.Name, o.Fingerprint = nodes[at].Name, nodes[at].Fingerprint() // follows a rename or a change
		if base, err := core.Outbound(core.Kind(o.Core), &nodes[at]); err != nil || !core.SameOutbound(base, o.Base) {
			o.Conflict = true
		}
		if nodes[at].Override == nil {
			nodes[at].Override = map[string]json.RawMessage{}
		}
		nodes[at].Override[o.Core] = o.Outbound
	}
	sub.Overrides = ovs
}

// Node returns the node with fingerprint fp of subscription subID (name tells
// apart servers that share one), with its own outbounds attached.
func (s *Store) Node(subID, fp, name string) (node.Node, bool) {
	sub, ok := s.Subscription(subID)
	if !ok {
		return node.Node{}, false
	}
	n, ok := findNode(&sub, fp, name)
	if !ok || n.Fingerprint() != fp {
		return node.Node{}, false
	}
	return n, true
}
