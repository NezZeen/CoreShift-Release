package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"

	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/node"
	"coreshift/engine/internal/store"
	"coreshift/engine/internal/subscription"
	"coreshift/engine/internal/tunlayer"
)

// The routing a panel sent with its servers (subscription.Routing) is
// applied by the TUN layer (tunlayer/provider.go) while the connected
// server is of that subscription, the user has not turned it off
// (store.Subscription.ProviderOff) and the user's own choice of what goes
// through the VPN is not "only the listed" (Options.Selective). Without
// the TUN layer, the cores serve the SOCKS port and send everything
// through the server: they have no routing of their own, and the split
// is made here, by the layer, so the proxy mode does not have it.

// providerOf returns the routing of the subscription that holds n, when it
// applies to a connection made with o. A server found in several
// subscriptions is taken from the selected one.
func (s *Service) providerOf(n node.Node, o Options) *subscription.Routing {
	st := s.cfg.Store
	if st == nil || !o.TUN || o.Selective {
		return nil
	}
	fp := n.Fingerprint()
	sel, _, _ := st.Selected()
	var found *store.Subscription
	subs := st.Subscriptions()
	for i := range subs {
		sub := &subs[i]
		if !slices.Contains(sub.Fingerprints(), fp) {
			continue
		}
		if found == nil || sub.ID == sel.Subscription {
			found = sub
		}
	}
	if found == nil || found.Provider == nil || found.ProviderOff || len(found.Provider.Rules) == 0 {
		return nil
	}
	return found.Provider
}

// providerKey tells which provider routing a connection made with o of n
// has, so that a change of it can be told from one that is not: "" for
// none.
func (s *Service) providerKey(n node.Node, o Options) string {
	rt := s.providerOf(n, o)
	if rt == nil {
		return ""
	}
	return providerHash(rt)
}

// lostSets is what could not be had for the provider's rules.
type lostSets struct {
	names []string
}

// providerSets turns the provider's routing into the TUN layer's: the
// categories (geosite, geoip) as rule sets of the base the user chose, the
// rest as they are. An item whose category cannot be had is left out, and
// a rule left with nothing to match by goes with it, never widened.
func (r *ruleSets) providerSets(ctx context.Context, o Options, rt *subscription.Routing, proxy *url.URL) (*tunlayer.Provider, lostSets) {
	ctx, cancel := context.WithTimeout(ctx, setsWait)
	defer cancel()
	src := sourceOf(o.Geo)
	type key struct {
		ip   bool
		name string
	}
	want := map[key]bool{}
	note := func(item string) {
		if kind, name, ok := strings.Cut(item, ":"); ok {
			switch kind {
			case "geosite":
				want[key{false, name}] = true
			case "geoip":
				if name != "private" {
					want[key{true, name}] = true
				}
			}
		}
	}
	for _, rule := range rt.Rules {
		for _, d := range rule.Domains {
			note(d)
		}
		for _, ip := range rule.IPs {
			note(ip)
		}
	}
	for _, d := range rt.DNS {
		for _, x := range slices.Concat(d.Domains, d.ExpectIPs) {
			note(x)
		}
	}
	got := map[key]userSet{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for k := range want {
		wg.Go(func() {
			u := r.userSet(ctx, src, k.ip, k.name, proxy)
			mu.Lock()
			got[k] = u
			mu.Unlock()
		})
	}
	wg.Wait()
	var lost lostSets
	for k, u := range got {
		if u.err != nil {
			lost.names = append(lost.names, kindOf(k.ip)+":"+k.name)
		}
	}
	slices.Sort(lost.names)
	setOf := func(ip bool, name string) (tunlayer.RuleSet, bool) {
		u := got[key{ip, name}]
		if u.err != nil || u.tag == "" {
			return tunlayer.RuleSet{}, false
		}
		return tunlayer.RuleSet{Tag: u.tag, Path: u.path}, true
	}
	names := func(items []string) (m tunlayer.NameMatch, ok bool) {
		for _, d := range items {
			kind, v, _ := strings.Cut(d, ":")
			switch kind {
			case "domain":
				m.Suffix = append(m.Suffix, v)
			case "full":
				m.Full = append(m.Full, v)
			case "keyword":
				m.Keyword = append(m.Keyword, v)
			case "regexp":
				m.Regex = append(m.Regex, v)
			case "geosite":
				if rs, found := setOf(false, v); found {
					m.Sets = append(m.Sets, rs)
				}
			}
		}
		return m, !m.Empty()
	}
	out := &tunlayer.Provider{Strategy: rt.Strategy}
	for _, rule := range rt.Rules {
		pr := tunlayer.ProviderRule{Action: rule.Action, Ports: portList(rule.Port), Protocol: rule.Protocol}
		if len(rule.Network) == 1 {
			pr.Network = rule.Network[0]
		}
		ok := true
		if len(rule.Domains) > 0 {
			pr.Names, ok = names(rule.Domains)
		}
		if ok && len(rule.IPs) > 0 {
			for _, ip := range rule.IPs {
				kind, v, _ := strings.Cut(ip, ":")
				switch {
				case kind == "geoip" && v == "private":
					pr.Private = true
				case kind == "geoip":
					if rs, found := setOf(true, v); found {
						pr.IPSets = append(pr.IPSets, rs)
					}
				default:
					if p, err := netip.ParsePrefix(ip); err == nil {
						pr.IPs = append(pr.IPs, p)
					}
				}
			}
			ok = len(pr.IPs) > 0 || pr.Private || len(pr.IPSets) > 0
		}
		if ok {
			out.Rules = append(out.Rules, pr)
		}
	}
	direct := directNames(rt)
	for _, d := range rt.DNS {
		// Only a plain address: the others (DNS over HTTPS, "localhost",
		// a resolver reached through the proxy) are not the direct kind
		// of server CoreShift's model has. And only for names the provider
		// itself sends around the VPN: asked directly, a name that goes
		// through it would be told to the network.
		addr, err := netip.ParseAddr(d.Address)
		if err != nil || len(d.Domains) == 0 || addr.IsLinkLocalUnicast() || addr.IsUnspecified() || addr.IsMulticast() {
			continue
		}
		m, ok := names(d.Domains)
		if !ok || !coveredBy(d.Domains, direct) {
			continue
		}
		pd := tunlayer.ProviderDNS{Address: addr, Names: m}
		for _, e := range d.ExpectIPs {
			kind, v, _ := strings.Cut(e, ":")
			switch {
			case kind == "geoip" && v != "private":
				if rs, found := setOf(true, v); found {
					pd.ExpectSet = append(pd.ExpectSet, rs)
				}
			case kind == "geoip":
			default:
				if p, err := netip.ParsePrefix(e); err == nil {
					pd.ExpectIPs = append(pd.ExpectIPs, p)
				}
			}
		}
		if len(d.ExpectIPs) > 0 && len(pd.ExpectIPs)+len(pd.ExpectSet) == 0 {
			continue // an answer could not be checked, so none is taken
		}
		out.DNS = append(out.DNS, pd)
	}
	return out, lost
}

// directNames is the names the provider's rules send around the VPN by the
// name alone, as the matchers they are written with.
func directNames(rt *subscription.Routing) map[string]bool {
	out := map[string]bool{}
	for _, r := range rt.Rules {
		if r.Action != subscription.RouteDirect || len(r.IPs) > 0 || r.Port != "" || len(r.Network) > 0 || len(r.Protocol) > 0 {
			continue
		}
		for _, d := range r.Domains {
			out[d] = true
		}
	}
	return out
}

// coveredBy reports whether every matcher of a DNS server's names is also a
// direct rule's by the name alone; categories are covered by the same
// category in a rule.
func coveredBy(items []string, direct map[string]bool) bool {
	for _, d := range items {
		if !direct[d] {
			return false
		}
	}
	return len(items) > 0
}

// portList turns "53,443,1000-2000" into sing-box's ports and ranges.
func portList(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		out = append(out, strings.Replace(p, "-", ":", 1))
	}
	return out
}

// providerHash is a short identity of a provider's routing.
func providerHash(rt *subscription.Routing) string {
	b, _ := json.Marshal(rt)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// providerNote tells the journal what the provider's routing came to: how
// many rules, and how many of them could not be had.
func (s *Service) providerNote(rt *subscription.Routing, p *tunlayer.Provider) {
	proxy, direct, block := rt.Counts()
	s.hub.publish(Event{Kind: "provider", Reason: "applied"}.withLine(msg.New("provider.applied",
		"rules", len(p.Rules), "proxy", proxy, "direct", direct, "block", block)))
	if lost := len(rt.Rules) - len(p.Rules); lost > 0 {
		s.hub.publish(Event{Kind: "provider", Reason: "lost"}.withLine(msg.New("provider.lost", "count", lost)))
	}
}

// noteProvider marks the connection pending when its subscription's
// provider routing is not the one it was made with.
func (s *Service) noteProvider(c store.Change) {
	if c.What != "subscription-updated" || s.cfg.Store == nil {
		return
	}
	s.mu.Lock()
	n, has, opts, active, conn := s.lastNode, s.hasLast, s.connOpts, s.status.State.active(), s.connProvider
	s.mu.Unlock()
	if !has || !active {
		return
	}
	if key := s.providerKey(n, opts); key != conn {
		s.mu.Lock()
		s.providerPending = true
		s.mu.Unlock()
	}
}

// providerView is what the app shows of a subscription's provider routing:
// whether it is on, how many rules there are of each kind, a few of each
// kind as samples, and what was left out.
type providerView struct {
	// Enabled: the user keeps it on (the switch; it applies with the TUN
	// layer and not with "only the listed" routing, which the app tells).
	Enabled bool `json:"enabled"`
	// Strategy is Xray's domain strategy, as the panel wrote it.
	Strategy string `json:"strategy"`
	Rules    int    `json:"rules"`
	Proxy    int    `json:"proxy"`
	Direct   int    `json:"direct"`
	Block    int    `json:"block"`
	// DNS counts the panel's DNS servers.
	DNS int `json:"dns"`
	// Skipped counts the rules left out, SkippedItems the matchers, and
	// SkippedDNS the DNS servers.
	Skipped      int      `json:"skipped"`
	SkippedItems int      `json:"skipped_items"`
	SkippedDNS   int      `json:"skipped_dns"`
	Notes        []string `json:"notes,omitempty"`
	// Samples are the first rules of each kind, in words.
	Samples []providerSample `json:"samples"`
}

type providerSample struct {
	Action string   `json:"action"`
	Rules  []string `json:"rules"`
}

const providerSampleRules, providerSampleItems = 8, 4

// providerSummary returns the view of sub's provider routing, nil if it
// has none.
func providerSummary(sub *store.Subscription) *providerView {
	rt := sub.Provider
	if rt == nil {
		return nil
	}
	v := &providerView{
		Enabled: !sub.ProviderOff, Strategy: rt.Strategy, Rules: len(rt.Rules), DNS: len(rt.DNS),
		Skipped: rt.Skipped, SkippedItems: rt.SkippedItems, SkippedDNS: rt.SkippedDNS, Notes: rt.Notes,
		Samples: []providerSample{},
	}
	v.Proxy, v.Direct, v.Block = rt.Counts()
	for _, action := range []string{subscription.RouteDirect, subscription.RouteProxy, subscription.RouteBlock} {
		smp := providerSample{Action: action, Rules: []string{}}
		for _, r := range rt.Rules {
			if r.Action == action && len(smp.Rules) < providerSampleRules {
				smp.Rules = append(smp.Rules, describeRule(r))
			}
		}
		v.Samples = append(v.Samples, smp)
	}
	return v
}

// describeRule says what a rule matches, shortly: its first matchers.
func describeRule(r subscription.RoutingRule) string {
	var parts []string
	add := func(items []string) {
		shown := items
		if len(shown) > providerSampleItems {
			shown = shown[:providerSampleItems]
		}
		s := strings.Join(shown, ", ")
		if more := len(items) - len(shown); more > 0 {
			s += fmt.Sprintf(" +%d", more)
		}
		if s != "" {
			parts = append(parts, s)
		}
	}
	add(r.Domains)
	add(r.IPs)
	if r.Port != "" {
		parts = append(parts, "port "+r.Port)
	}
	if len(r.Network) > 0 {
		parts = append(parts, strings.Join(r.Network, "/"))
	}
	add(r.Protocol)
	if len(parts) == 0 {
		return "*"
	}
	return strings.Join(parts, "; ")
}
