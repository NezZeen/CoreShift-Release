package tunlayer

import (
	"fmt"
	"net/netip"
	"slices"
)

func buildDNS(o Options) (obj, error) {
	remote, err := parseUpstream(o.DNS.Remote)
	if err != nil {
		return nil, err
	}
	directUp, err := parseUpstream(o.DNS.Direct)
	if err != nil {
		return nil, err
	}
	if !directUp.isIP() {
		return nil, fmt.Errorf("tunlayer: direct DNS server %q must be an IP address", o.DNS.Direct)
	}
	if a, _ := netip.ParseAddr(directUp.Host); a.IsLinkLocalUnicast() && a.Zone() == "" {
		// Every lookup would fail on dialling it ("invalid argument").
		return nil, fmt.Errorf("tunlayer: direct DNS server %q is link-local and needs an interface (%%zone)", o.DNS.Direct)
	}

	remoteSrv := remote.server(tagDNSRemote)
	remoteSrv["detour"] = tagProxy
	if !remote.isIP() {
		remoteSrv["domain_resolver"] = tagDNSDirect
	}
	// No detour: new-style DNS servers dial directly by default.
	servers := []any{remoteSrv, directUp.server(tagDNSDirect)}

	// The network's own resolvers stand behind the direct one (see
	// DNSOptions.DirectFallback).
	chain := &directChain{}
	for _, a := range o.DNS.DirectFallback {
		if len(chain.tags) == maxDirectFallback {
			break
		}
		if !a.IsValid() || a.String() == directUp.Host || (a.IsLinkLocalUnicast() && a.Zone() == "") || slices.Contains(chain.addrs, a) {
			continue
		}
		tag := fmt.Sprintf("%s%d", tagDNSNetwork, len(chain.tags)+1)
		servers = append(servers, upstream{Type: "udp", Host: a.String()}.server(tag))
		chain.tags, chain.addrs = append(chain.tags, tag), append(chain.addrs, a)
	}

	var rules []any
	if procs := slices.Concat(o.BypassProcesses, o.DirectDNSProcesses); len(procs) > 0 {
		// Cores resolving their proxy server must not depend on the proxy,
		// and fake addresses are of no use to the daemon.
		rules = append(rules, chain.rules(obj{"process_path": procs})...)
	}
	if len(o.DNS.BlockSuffixes) > 0 {
		rules = append(rules, obj{"domain_suffix": o.DNS.BlockSuffixes, "action": "predefined", "rcode": "NXDOMAIN"})
	}
	// Browsers set to find a proxy by themselves look for "wpad" in the
	// network's domains. Found, it would send them through the network's
	// proxy, past the VPN, the very thing a company's network does to them.
	rules = append(rules, obj{"domain_regex": []string{wpadPattern}, "action": "predefined", "rcode": "NXDOMAIN"})
	// The network's own names, asked of its resolver (the direct one, when
	// that is the network's already). Its answer counts only when it is an
	// address in the network: the domains are what the network announces,
	// and a hostile Wi-Fi announcing "google.com" must not get the names
	// under it out of the VPN. Any other answer, or none, and the name goes
	// on to the rules below, as if it were nobody's. The addresses in the
	// network go direct anyway (ExcludeLAN), so no route rule is needed.
	if local := o.localResolver(); local.IsValid() {
		server := tagDNSDirect
		if local.String() != directUp.Host {
			server = tagDNSLocal
			servers = append(servers, upstream{Type: "udp", Host: local.String()}.server(server))
		}
		inNetwork := func(key string, value any, tag string) {
			rules = append(rules,
				obj{key: value, "action": "evaluate", "server": server, "tag": tag, "timeout": directAttemptTimeout},
				obj{"action": "respond", "match_response": tag, "ip_is_private": true},
			)
		}
		if len(o.DNS.LocalSuffixes) > 0 {
			inNetwork("domain_suffix", o.DNS.LocalSuffixes, "local-domains")
		}
		inNetwork("domain_regex", []string{singleLabelPattern}, "local-single")
	}
	if !o.ipv6() {
		rules = append(rules, obj{"domain": ipv6Probes, "action": "predefined", "rcode": "NOERROR"})
	}
	if o.DNS.BlockBrowserDoH {
		rules = append(rules, obj{"domain": []string{firefoxCanary}, "action": "predefined", "rcode": "NXDOMAIN"})
	}
	if o.DNS.FakeIP {
		fake := obj{"type": "fakeip", "tag": tagDNSFakeIP, "inet4_range": o.DNS.FakeIPRange.String()}
		if o.DNS.FakeIPRange6.IsValid() {
			fake["inet6_range"] = o.DNS.FakeIPRange6.String()
		}
		servers = append(servers, fake)
	}
	// fakeIP answers A and AAAA queries (of names matched by key, if any)
	// with fake addresses. Their TTL is cut from sing-box's 600 s to
	// fakeIPTTL: apps that cache names themselves (browsers, games,
	// Electron apps) would otherwise keep dialling a fake address for up to
	// ten minutes after the tunnel is gone, and nothing but the tunnel can
	// reach one.
	fakeIP := func(key string, value any) {
		rule := obj{"query_type": []string{"A", "AAAA"}, "server": tagDNSFakeIP, "rewrite_ttl": fakeIPTTL}
		if key != "" {
			rule[key] = value
		}
		rules = append(rules, rule)
	}
	// proxied sends names matched by key to the tunnel's resolver, or fake
	// addresses for them.
	proxied := func(key string, value any) {
		if o.DNS.FakeIP {
			fakeIP(key, value)
		}
		rules = append(rules, obj{key: value, "server": tagDNSRemote})
	}
	// direct sends names matched by key to the direct resolver; on a host
	// without IPv6 their AAAA queries are answered empty first. An empty key
	// matches every name.
	direct := func(key string, value any) {
		aaaa := obj{"query_type": []string{"AAAA"}, "action": "predefined", "rcode": "NOERROR"}
		match := obj{}
		if key != "" {
			aaaa[key], match[key] = value, value
		}
		if o.DNS.DirectIPv4Only && o.ipv6() {
			rules = append(rules, aaaa)
		}
		// Without a key the direct resolver is the final one, or, with
		// resolvers behind it, a rule for every name that is left.
		if key != "" || chain.any() {
			rules = append(rules, chain.rules(match)...)
		}
	}
	// In the order of the route rules (buildRoute): the user's lists, the
	// user's rules, the presets.
	if len(o.DNS.ProxySuffixes) > 0 {
		proxied("domain_suffix", o.DNS.ProxySuffixes)
	}
	if !o.Selective && len(o.DNS.DirectSuffixes) > 0 {
		direct("domain_suffix", o.DNS.DirectSuffixes)
	}
	for _, r := range o.Rules {
		for key, value := range r.match(true) { // the one condition, if any
			switch r.Action {
			case ActionBlock:
				rules = append(rules, obj{key: value, "action": "predefined", "rcode": "NXDOMAIN"})
			case ActionDirect:
				direct(key, value)
			default:
				proxied(key, value)
			}
		}
	}
	if len(o.DNS.BlockRuleSets) > 0 {
		rules = append(rules, obj{"rule_set": ruleSetTags(o.DNS.BlockRuleSets), "action": "predefined", "rcode": "NXDOMAIN"})
	}
	if p := o.provider(); p != nil {
		srv, rs := o.providerDNSServers()
		servers, rules = append(servers, srv...), append(rules, rs...)
		for _, r := range p.Rules {
			if !r.nameOnly() {
				continue
			}
			for _, c := range r.Names.conditions() {
				for key, value := range c {
					switch r.Action {
					case ActionBlock:
						rules = append(rules, obj{key: value, "action": "predefined", "rcode": "NXDOMAIN"})
					case ActionDirect:
						direct(key, value)
					default:
						proxied(key, value)
					}
				}
			}
		}
	}
	if len(o.DNS.PinnedSuffixes) > 0 {
		proxied("domain_suffix", o.DNS.PinnedSuffixes)
	}
	if len(o.DNS.PinnedRuleSets) > 0 {
		proxied("rule_set", ruleSetTags(o.DNS.PinnedRuleSets))
	}
	if len(o.DNS.ProxyRuleSets) > 0 {
		proxied("rule_set", ruleSetTags(o.DNS.ProxyRuleSets))
	}
	final := tagDNSRemote
	if o.Selective {
		direct("", nil)
		final = tagDNSDirect
	} else {
		// The preset's names get real addresses: with HomeCheck, whether
		// they go direct depends on them.
		if len(o.DNS.HomeSuffixes) > 0 {
			direct("domain_suffix", o.DNS.HomeSuffixes)
		}
		if len(o.DNS.DirectRuleSets) > 0 {
			direct("rule_set", ruleSetTags(o.DNS.DirectRuleSets))
		}
		if o.DNS.FakeIP {
			fakeIP("", nil)
		}
	}

	dns := obj{"servers": servers, "rules": rules, "final": final, "timeout": dnsTimeout}
	if !o.ipv6() {
		dns["strategy"] = "ipv4_only"
	}
	return dns, nil
}
