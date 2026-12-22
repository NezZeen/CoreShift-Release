package tunlayer

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// The routing a subscription's panel sent (an Xray config's routing and
// dns), in the TUN layer's terms: the service turns the matchers into
// these, with the categories (geosite, geoip) as rule sets it has fetched.
//
// Where the rules stand, first to last, the first that matches deciding:
// the layer's own (leak guard, DNS, the local network, the core's own
// traffic), the user's lists and rules (DirectApps, ProxyApps,
// ProxySuffixes, DirectIPs..., Rules, the ad block), then the provider's,
// then the final rule, the proxy. CoreShift's own presets (the Russian
// one) are not used with it: the provider's rules are the split.
//
// The provider's domain strategy decides when a name is looked up for the
// rules by address: "asis" never; "ipondemand" at the first rule by
// address; "ipifnonmatch" when no rule by name matched, so the rules by
// name go first and then those by address (Xray's two passes).

// NameMatch is what a rule says about a name: suffixes (domain:), whole
// names (full:), parts (keyword:), patterns (regexp:) and sets of names
// (geosite:).
type NameMatch struct {
	Suffix, Full, Keyword, Regex []string
	Sets                         []RuleSet
}

func (m NameMatch) Empty() bool {
	return len(m.Suffix)+len(m.Full)+len(m.Keyword)+len(m.Regex)+len(m.Sets) == 0
}

// ProviderRule is one rule of the provider's; its conditions all must hold.
type ProviderRule struct {
	Action string // ActionProxy, ActionDirect or ActionBlock
	Names  NameMatch
	// IPs, Private (geoip:private) and IPSets (geoip:) are the addresses.
	IPs     []netip.Prefix
	Private bool
	IPSets  []RuleSet
	// Ports are single ports ("443") and ranges ("1000:2000").
	Ports    []string
	Network  string // "tcp", "udp", or "" for both
	Protocol []string
}

func (r ProviderRule) hasIP() bool { return len(r.IPs) > 0 || r.Private || len(r.IPSets) > 0 }

// nameOnly: the rule is decided by the name alone, which DNS can see too.
func (r ProviderRule) nameOnly() bool {
	return !r.Names.Empty() && !r.hasIP() && len(r.Ports) == 0 && r.Network == "" && len(r.Protocol) == 0
}

// ProviderDNS is a DNS server of the provider's, for the names it lists.
// Answers count only when they are in ExpectIPs, if any.
type ProviderDNS struct {
	Address   netip.Addr
	Names     NameMatch
	ExpectIPs []netip.Prefix
	ExpectSet []RuleSet
}

// Provider is the provider's routing.
type Provider struct {
	Strategy string // "asis", "ipifnonmatch" or "ipondemand"
	Rules    []ProviderRule
	DNS      []ProviderDNS
}

// provider returns the provider's rules when they apply: not with the
// user's own choice of what goes through the VPN (Selective).
func (o Options) provider() *Provider {
	if o.Provider == nil || o.Selective || len(o.Provider.Rules) == 0 {
		return nil
	}
	return o.Provider
}

// providerRuleSets are the sets the provider's rules and DNS refer to.
func (o Options) providerRuleSets() []RuleSet {
	p := o.provider()
	if p == nil {
		return nil
	}
	var sets []RuleSet
	for _, r := range p.Rules {
		sets = append(sets, r.Names.Sets...)
		sets = append(sets, r.IPSets...)
	}
	for _, d := range p.DNS {
		sets = append(sets, d.Names.Sets...)
		sets = append(sets, d.ExpectSet...)
	}
	return sets
}

// nameConditions returns the alternatives of m as conditions, each of one
// kind.
func (m NameMatch) conditions() []obj {
	var out []obj
	if len(m.Suffix) > 0 {
		out = append(out, obj{"domain_suffix": m.Suffix})
	}
	if len(m.Full) > 0 {
		out = append(out, obj{"domain": m.Full})
	}
	if len(m.Keyword) > 0 {
		out = append(out, obj{"domain_keyword": m.Keyword})
	}
	if len(m.Regex) > 0 {
		out = append(out, obj{"domain_regex": m.Regex})
	}
	if len(m.Sets) > 0 {
		out = append(out, obj{"rule_set": ruleSetTags(m.Sets)})
	}
	return out
}

// anyOf joins alternatives: the one itself, or a logical "or".
func anyOf(alts []obj) obj {
	if len(alts) == 1 {
		return alts[0]
	}
	rules := make([]any, len(alts))
	for i, a := range alts {
		rules[i] = a
	}
	return obj{"type": "logical", "mode": "or", "rules": rules}
}

// condition returns the match of r, nil for a rule with no condition.
func (r ProviderRule) condition() obj {
	var groups []obj
	if alts := r.Names.conditions(); len(alts) > 0 {
		groups = append(groups, anyOf(alts))
	}
	var addr []obj
	if len(r.IPs) > 0 {
		addr = append(addr, obj{"ip_cidr": prefixStrings(r.IPs)})
	}
	if r.Private {
		addr = append(addr, obj{"ip_is_private": true})
	}
	if len(r.IPSets) > 0 {
		addr = append(addr, obj{"rule_set": ruleSetTags(r.IPSets)})
	}
	if len(addr) > 0 {
		groups = append(groups, anyOf(addr))
	}
	var ports, ranges []string
	for _, p := range r.Ports {
		if strings.Contains(p, ":") {
			ranges = append(ranges, p)
		} else {
			ports = append(ports, p)
		}
	}
	var port []obj
	if len(ports) > 0 {
		n := make([]int, len(ports))
		for i, p := range ports {
			n[i], _ = strconv.Atoi(p)
		}
		port = append(port, obj{"port": n})
	}
	if len(ranges) > 0 {
		port = append(port, obj{"port_range": ranges})
	}
	if len(port) > 0 {
		groups = append(groups, anyOf(port))
	}
	if r.Network != "" {
		groups = append(groups, obj{"network": r.Network})
	}
	if len(r.Protocol) > 0 {
		groups = append(groups, obj{"protocol": r.Protocol})
	}
	switch len(groups) {
	case 0:
		return nil
	case 1:
		return groups[0]
	}
	rules := make([]any, len(groups))
	for i, g := range groups {
		rules[i] = g
	}
	return obj{"type": "logical", "mode": "and", "rules": rules}
}

// routeRule returns the route rule of r.
func (r ProviderRule) routeRule() obj {
	m := r.condition()
	if m == nil {
		// Xray's catch-all: every connection.
		m = obj{"network": []string{"tcp", "udp"}}
	}
	switch r.Action {
	case ActionBlock:
		m["action"] = "reject"
	case ActionDirect:
		m["outbound"] = tagDirect
	default:
		m["outbound"] = tagProxy
	}
	return m
}

// providerRules returns the route rules of the provider's rules, with the
// lookup of names where the strategy wants it, and nil without a provider.
func (o Options) providerRules() []any {
	p := o.provider()
	if p == nil {
		return nil
	}
	resolve := obj{"action": "resolve", "server": tagDNSRemote, "strategy": "ipv4_only"}
	if o.ipv6() {
		resolve["strategy"] = "prefer_ipv4"
	}
	var rules []any
	switch p.Strategy {
	case "ipifnonmatch":
		var later []any
		for _, r := range p.Rules {
			if r.hasIP() {
				later = append(later, r.routeRule())
			} else {
				rules = append(rules, r.routeRule())
			}
		}
		if len(later) > 0 {
			rules = append(append(rules, resolve), later...)
		}
	case "ipondemand":
		resolved := false
		for _, r := range p.Rules {
			if r.hasIP() && !resolved {
				rules, resolved = append(rules, resolve), true
			}
			rules = append(rules, r.routeRule())
		}
	default:
		for _, r := range p.Rules {
			rules = append(rules, r.routeRule())
		}
	}
	return rules
}

// providerDNSServers returns the provider's DNS servers and the rules
// that send the names they are for to them; answers outside ExpectIPs are
// set aside, and the name goes on to the rules after.
func (o Options) providerDNSServers() (servers, rules []any) {
	p := o.provider()
	if p == nil {
		return nil, nil
	}
	n := 0
	for i, d := range p.DNS {
		tag := fmt.Sprintf("provider%d", i+1)
		servers = append(servers, upstream{Type: "udp", Host: d.Address.String()}.server(tag))
		for _, c := range d.Names.conditions() {
			if len(d.ExpectIPs)+len(d.ExpectSet) == 0 {
				c["server"] = tag
				rules = append(rules, c)
				continue
			}
			n++
			ans := fmt.Sprintf("%s-%d", tag, n)
			c["action"], c["server"], c["tag"], c["timeout"] = "evaluate", tag, ans, directAttemptTimeout
			rules = append(rules, c)
			if len(d.ExpectIPs) > 0 {
				rules = append(rules, obj{"action": "respond", "match_response": ans, "ip_cidr": prefixStrings(d.ExpectIPs)})
			}
			if len(d.ExpectSet) > 0 {
				rules = append(rules, obj{"action": "respond", "match_response": ans, "rule_set": ruleSetTags(d.ExpectSet)})
			}
		}
	}
	return servers, rules
}
