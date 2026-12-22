package tunlayer

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

// testProvider is the routing of a Remnawave-like panel: sites of the
// country and its addresses around the VPN, some names through it, torrents
// and mail refused.
func testProvider(strategy string) *Provider {
	ru := RuleSet{Tag: "geosite-category-ru", Path: "/rules/ru.srs"}
	google := RuleSet{Tag: "geosite-google", Path: "/rules/google.srs"}
	geoipRU := RuleSet{Tag: "geoip-ru", Path: "/rules/geoip-ru.srs"}
	return &Provider{
		Strategy: strategy,
		Rules: []ProviderRule{
			{Action: ActionBlock, Protocol: []string{"bittorrent"}},
			{Action: ActionDirect, Names: NameMatch{Sets: []RuleSet{ru}, Suffix: []string{"site.example"}, Keyword: []string{"bank"}}},
			{Action: ActionDirect, IPSets: []RuleSet{geoipRU}, Private: true, IPs: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}},
			{Action: ActionProxy, Names: NameMatch{Sets: []RuleSet{google}, Full: []string{"www.full.example"}, Regex: []string{`^cdn[0-9]+\.ex\.example$`}}},
			{Action: ActionBlock, Ports: []string{"25", "1000:2000"}, Network: "tcp"},
		},
		DNS: []ProviderDNS{{
			Address: netip.MustParseAddr("203.0.113.53"), Names: NameMatch{Sets: []RuleSet{ru}, Suffix: []string{"site.example"}},
			ExpectSet: []RuleSet{geoipRU},
		}},
	}
}

func providerOptions(strategy string) Options {
	o := baseOptions()
	o.RefuseIPv6 = true
	o.Address6 = DefaultAddress6
	o.ExcludeLAN = true
	o.DirectApps = []string{"qbittorrent.exe"}
	o.DNS.ProxySuffixes = []string{"user-proxy.example"}
	o.DNS.DirectSuffixes = []string{"user-direct.example"}
	o.DNS.BlockSuffixes = []string{"blocked.example"}
	o.DNS.BlockRuleSets = []RuleSet{{Tag: "geosite-category-ads-all", Path: "/rules/ads.srs"}}
	o.Rules = []Rule{
		{Action: ActionDirect, Domains: []string{"rule-direct.example"}},
		{Action: ActionDirect, Set: &RuleSet{Tag: "user-geoip-cn", Path: "/rules/cn.srs"}, SetIP: true},
	}
	o.Provider = testProvider(strategy)
	return o
}

func routeRules(t *testing.T, o Options) []any {
	t.Helper()
	return list(sub(render(t, o), "route"), "rules")
}

// at returns the index of the first rule that has all of m's keys with the
// same values, or fails.
func at(t *testing.T, rules []any, m map[string]any) int {
	t.Helper()
	want, _ := json.Marshal(m)
	var wantM map[string]any
	_ = json.Unmarshal(want, &wantM)
	for i, r := range rules {
		rm, _ := r.(map[string]any)
		ok := true
		for k, v := range wantM {
			if !reflect.DeepEqual(rm[k], v) {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	t.Fatalf("no rule %v in %v", m, rules)
	return -1
}

func TestProviderRulesComeAfterTheUsersAndTheLayersOwn(t *testing.T) {
	rules := routeRules(t, providerOptions("ipifnonmatch"))
	order := []int{
		at(t, rules, map[string]any{"action": "sniff"}),
		at(t, rules, map[string]any{"protocol": "dns", "action": "hijack-dns"}),
		at(t, rules, map[string]any{"domain_suffix": []string{"blocked.example"}, "action": "reject"}),
		at(t, rules, map[string]any{"outbound": "direct", "process_path_regex": []string{`(?i)(^|[\\/])qbittorrent\.exe$`}}),
		at(t, rules, map[string]any{"ip_cidr": lanRanges, "outbound": "direct"}),
		at(t, rules, map[string]any{"domain_suffix": []string{"user-proxy.example"}, "outbound": "proxy"}),
		at(t, rules, map[string]any{"domain_suffix": []string{"user-direct.example"}, "outbound": "direct"}),
		at(t, rules, map[string]any{"domain_suffix": []string{"rule-direct.example"}, "outbound": "direct"}),
		at(t, rules, map[string]any{"rule_set": []string{"geosite-category-ads-all"}, "action": "reject"}),
		at(t, rules, map[string]any{"rule_set": []string{"user-geoip-cn"}, "outbound": "direct"}),
		at(t, rules, map[string]any{"protocol": []string{"bittorrent"}, "action": "reject"}),
	}
	for i := 1; i < len(order); i++ {
		if order[i] <= order[i-1] {
			t.Fatalf("rules out of order: %v\n%v", order, rules)
		}
	}
	if got := sub(render(t, providerOptions("ipifnonmatch")), "route")["final"]; got != "proxy" {
		t.Errorf("final %v", got)
	}
}

// holding returns the index of the first rule at or after from whose JSON
// holds text, or fails.
func holding(t *testing.T, rules []any, from int, text string) int {
	t.Helper()
	for i := from; i < len(rules); i++ {
		if b, _ := json.Marshal(rules[i]); strings.Contains(string(b), text) {
			return i
		}
	}
	t.Fatalf("no rule with %s from %d in %v", text, from, rules)
	return -1
}

func TestProviderStrategyDecidesWhereNamesAreLookedUp(t *testing.T) {
	const lookup = `"action":"resolve"`
	// The provider's rules stand after the ad block; the user's address rule
	// (with its own lookup) is before them.
	start := func(rules []any) int { return holding(t, rules, 0, `"protocol":["bittorrent"]`) }
	// ipifnonmatch: every rule without an address (torrents, names, a
	// port), then the lookup, then the rule with addresses.
	rules := routeRules(t, providerOptions("ipifnonmatch"))
	from := start(rules)
	port := holding(t, rules, from, `"port":[25]`)
	look := holding(t, rules, from, lookup)
	addr := holding(t, rules, from, `"ip_is_private":true`)
	if !(port < look && look < addr) {
		t.Errorf("ipifnonmatch: port %d, lookup %d, addresses %d", port, look, addr)
	}
	// ipondemand: in the order written, the lookup just before the first
	// rule with addresses.
	rules = routeRules(t, providerOptions("ipondemand"))
	from = start(rules)
	names := holding(t, rules, from, `"site.example"`)
	look = holding(t, rules, from, lookup)
	addr = holding(t, rules, from, `"ip_is_private":true`)
	full := holding(t, rules, from, `"www.full.example"`)
	if !(names < look && look == addr-1 && addr < full) {
		t.Errorf("ipondemand: names %d, lookup %d, addresses %d, later names %d", names, look, addr, full)
	}
	// asis: the provider's rules look nothing up.
	rules = routeRules(t, providerOptions("asis"))
	for _, r := range rules[start(rules):] {
		if m, _ := r.(map[string]any); m["action"] == "resolve" {
			t.Errorf("asis looks names up: %v", m)
		}
	}
}

func TestProviderConditionsAreAllOfThemAtOnceAndAnyOfTheEntries(t *testing.T) {
	rules := routeRules(t, providerOptions("asis"))
	r := rules[at(t, rules, map[string]any{"type": "logical", "mode": "or", "outbound": "proxy"})].(map[string]any)
	if len(list(r, "rules")) != 3 { // set, whole name, pattern
		t.Errorf("names are alternatives: %v", r)
	}
	// A port rule on tcp: both at once.
	m := rules[at(t, rules, map[string]any{"type": "logical", "mode": "and", "action": "reject"})].(map[string]any)
	if len(list(m, "rules")) != 2 {
		t.Errorf("port and network: %v", m)
	}
}

func TestProviderCatchAllEndsTheList(t *testing.T) {
	o := providerOptions("asis")
	o.Provider.Rules = append(o.Provider.Rules, ProviderRule{Action: ActionDirect})
	rules := routeRules(t, o)
	if i := at(t, rules, map[string]any{"network": []string{"tcp", "udp"}, "outbound": "direct"}); i != len(rules)-1 {
		t.Errorf("catch-all at %d of %d", i, len(rules))
	}
}

func TestProviderIsNotUsedWithOnlyTheListedThroughTheVPN(t *testing.T) {
	o := providerOptions("ipifnonmatch")
	o.Selective = true
	plain := o
	plain.Provider = nil
	a, _ := Build(o)
	b, _ := Build(plain)
	if string(a) != string(b) {
		t.Error("selective mode takes the provider's rules")
	}
}

func TestWithoutProviderTheConfigIsAsBefore(t *testing.T) {
	o := userRulesOptions()
	a, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	o.Provider = &Provider{Strategy: "asis"} // no rules: none
	b, _ := Build(o)
	if string(a) != string(b) {
		t.Error("an empty provider changes the config")
	}
	if strings.Contains(string(a), "provider") {
		t.Error("provider in a config without one")
	}
}

func TestProviderRuleSetsAreDefinedOnce(t *testing.T) {
	o := providerOptions("ipifnonmatch")
	o.Provider.Rules = append(o.Provider.Rules, o.Provider.Rules[1]) // the same sets again
	sets := list(sub(render(t, o), "route"), "rule_set")
	seen := map[string]bool{}
	for _, s := range sets {
		tag := s.(map[string]any)["tag"].(string)
		if seen[tag] {
			t.Errorf("%s defined twice", tag)
		}
		seen[tag] = true
	}
	for _, tag := range []string{"geosite-category-ru", "geosite-google", "geoip-ru"} {
		if !seen[tag] {
			t.Errorf("no set %s", tag)
		}
	}
}

func TestProviderNamesAreDecidedByDNSToo(t *testing.T) {
	dns := sub(render(t, providerOptions("ipifnonmatch")), "dns")
	rules := list(dns, "rules")
	// The provider's server for its names, its answer kept only in the set.
	srv := find(list(dns, "servers"), map[string]any{"tag": "provider1"})
	if srv == nil || srv["server"] != "203.0.113.53" {
		t.Fatalf("no provider server: %v", list(dns, "servers"))
	}
	ev := at(t, rules, map[string]any{"action": "evaluate", "server": "provider1"})
	resp := at(t, rules, map[string]any{"action": "respond", "rule_set": []string{"geoip-ru"}})
	// Names direct by the provider are resolved by the direct resolver (real addresses),
	// those through the VPN get a fake address, ahead of the user's own lists' names only
	// for the names they do not decide.
	direct := at(t, rules, map[string]any{"domain_suffix": []string{"site.example"}, "server": "direct"})
	fake := at(t, rules, map[string]any{"domain": []string{"www.full.example"}, "server": "fakeip"})
	if !(ev < resp && resp < direct && direct < fake) {
		t.Errorf("dns order: evaluate %d, respond %d, direct %d, fake %d", ev, resp, direct, fake)
	}
	// Rules by protocol or port are not names: DNS says nothing of them.
	for _, r := range rules {
		if m, _ := r.(map[string]any); m["protocol"] != nil || m["port"] != nil {
			t.Errorf("DNS rule for a connection's own: %v", m)
		}
	}
	// A rule of names that is blocked gets no answer.
	o := providerOptions("asis")
	o.Provider.Rules = append([]ProviderRule{{Action: ActionBlock, Names: NameMatch{Suffix: []string{"tracker.example"}}}}, o.Provider.Rules...)
	dns = sub(render(t, o), "dns")
	at(t, list(dns, "rules"), map[string]any{"domain_suffix": []string{"tracker.example"}, "action": "predefined", "rcode": "NXDOMAIN"})
}

func TestProviderUserNamesBeatTheProviderInDNSAndRoute(t *testing.T) {
	o := providerOptions("asis")
	o.Provider.Rules = append([]ProviderRule{{Action: ActionDirect, Names: NameMatch{Suffix: []string{"user-proxy.example"}}}}, o.Provider.Rules...)
	dnsRules := list(sub(render(t, o), "dns"), "rules")
	user := at(t, dnsRules, map[string]any{"domain_suffix": []string{"user-proxy.example"}, "server": "remote"})
	prov := at(t, dnsRules, map[string]any{"domain_suffix": []string{"user-proxy.example"}, "server": "direct"})
	if user > prov {
		t.Error("the provider's rule is above the user's list in DNS")
	}
	rules := list(sub(render(t, o), "route"), "rules")
	user = at(t, rules, map[string]any{"domain_suffix": []string{"user-proxy.example"}, "outbound": "proxy"})
	prov = at(t, rules, map[string]any{"domain_suffix": []string{"user-proxy.example"}, "outbound": "direct"})
	if user > prov {
		t.Error("the provider's rule is above the user's list in the route")
	}
}
