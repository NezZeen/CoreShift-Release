package tunlayer

import (
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestSingBoxAcceptsConfig validates generated configs with a real sing-box.
// Set SINGBOX_BIN to the executable to run it, e.g.
//
//	SINGBOX_BIN=testdata/bin/sing-box.exe go test ./internal/tunlayer -run SingBox
func TestSingBoxAcceptsConfig(t *testing.T) {
	bin := os.Getenv("SINGBOX_BIN")
	if bin == "" {
		t.Skip("SINGBOX_BIN not set")
	}
	geosite := compileRuleSet(t, bin, `{"domain_suffix":["example.ru"]}`)
	geoip := compileRuleSet(t, bin, `{"ip_cidr":["203.0.113.0/24"]}`)
	variants := map[string]func(*Options){
		"defaults": func(*Options) {},
		"upstream credentials": func(o *Options) {
			o.UpstreamUser, o.UpstreamPass = "0123456789abcdef", "0123456789abcdef0123456789abcdef"
		},
		"no fakeip": func(o *Options) {
			o.DNS.FakeIP = false
		},
		"the network's own names": func(o *Options) {
			o.DNS.LocalSuffixes = []string{"corp.example", "lan"}
			o.DNS.LocalResolver = netip.MustParseAddr("10.1.2.3")
		},
		"leak protection": func(o *Options) {
			o.DNS.BlockBrowserDoH = true
			o.DNS.BlockDoT = true
		},
		"bypass": func(o *Options) {
			o.BypassProcesses = []string{`C:\Program Files\CoreShift\cores\xray.exe`}
			o.BypassAddresses = []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}
		},
		"direct apps": func(o *Options) {
			o.DirectApps = []string{"qbittorrent.exe", "Steam.exe"}
		},
		"direct apps on an IPv4-only host": func(o *Options) {
			o.DirectApps = []string{"qbittorrent.exe"}
			o.Address6 = DefaultAddress6
			o.DNS.DirectIPv4Only = true
		},
		"own lists": func(o *Options) {
			o.DNS.DirectSuffixes = []string{"ru"}
			o.DNS.ProxySuffixes = []string{"blocked.ru"}
			o.DNS.BlockSuffixes = []string{"ads.example"}
			o.DirectIPs = []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}
			o.ProxyIPs = []netip.Prefix{netip.MustParsePrefix("91.108.4.0/22"), netip.MustParsePrefix("2001:67c:4e8::/48")}
			o.ProxyApps = []string{"Telegram.exe"}
		},
		"selective": func(o *Options) {
			o.Selective = true
			o.Address6 = DefaultAddress6
			o.DNS.DirectIPv4Only = true
			o.DNS.ProxySuffixes = []string{"youtube.com"}
			o.ProxyIPs = []netip.Prefix{netip.MustParsePrefix("91.108.4.0/22")}
			o.ProxyApps = []string{"Telegram.exe"}
		},
		"selective without fakeip": func(o *Options) {
			o.Selective = true
			o.DNS.FakeIP = false
			o.DNS.ProxySuffixes = []string{"youtube.com"}
		},
		"direct domains": func(o *Options) {
			o.DNS.DirectSuffixes = []string{"ru", "lan"}
			o.DNS.DirectRuleSets = []RuleSet{{Tag: "geosite-ru", URL: "https://example.org/geosite-ru.srs"}}
		},
		"local geo rule sets": func(o *Options) {
			o.DNS.DirectSuffixes = []string{"ru"}
			o.DNS.DirectRuleSets = []RuleSet{{Tag: "geosite-ru", Path: geosite}}
			o.DNS.DirectIPRuleSets = []RuleSet{{Tag: "geoip-ru", Path: geoip}}
			o.DNS.ProxyRuleSets = []RuleSet{{Tag: "geosite-media-ru-blocked", Path: geosite}, {Tag: "geosite-google", Path: geosite}}
			o.DNS.ProxySuffixes = []string{"google.com", "googlevideo.com"}
			o.DNS.PinnedSuffixes = []string{"google.com"}
		},
		"user rules and ad block": func(o *Options) {
			o.Address6 = DefaultAddress6
			o.DNS.DirectIPv4Only = true
			o.DNS.BlockSuffixes = []string{"ads.example"}
			o.DNS.PinnedSuffixes = []string{"google.com"}
			o.DNS.PinnedRuleSets = []RuleSet{{Tag: "geosite-google", Path: geosite}}
			o.DNS.DirectIPRuleSets = []RuleSet{{Tag: "geoip-ru", Path: geoip}}
			ads := RuleSet{Tag: "geosite-category-ads-all", Path: geosite}
			o.DNS.BlockRuleSets = []RuleSet{ads}
			o.Rules = []Rule{
				{Action: ActionProxy, Set: &RuleSet{Tag: "user-geosite-youtube", Path: geosite}},
				{Action: ActionDirect, Set: &RuleSet{Tag: "user-geoip-ru", Path: geoip}, SetIP: true},
				{Action: ActionBlock, Set: &RuleSet{Tag: "user-geoip-cn", Path: geoip}, SetIP: true},
				{Action: ActionDirect, Domains: []string{"bank.example"}},
				{Action: ActionBlock, IPs: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}},
				{Action: ActionBlock, Set: &ads},
			}
		},
		"user rules, selective": func(o *Options) {
			o.Selective = true
			o.DNS.DirectIPRuleSets = []RuleSet{{Tag: "geoip-ru", Path: geoip}}
			o.Rules = []Rule{
				{Action: ActionProxy, Set: &RuleSet{Tag: "user-geoip-ru", Path: geoip}, SetIP: true},
			}
			o.DNS.BlockRuleSets = []RuleSet{{Tag: "geosite-category-ads-all", Path: geosite}}
		},
		"russian sites abroad through the proxy": func(o *Options) {
			o.Address6 = DefaultAddress6
			o.DNS.DirectSuffixes = []string{"lan", "bank.example"}
			o.DNS.HomeSuffixes = []string{"ru", "su", "xn--p1ai"}
			o.DNS.HomeCheck = true
			o.DNS.DirectRuleSets = []RuleSet{{Tag: "geosite-category-ru", Path: geosite}}
			o.DNS.DirectIPRuleSets = []RuleSet{{Tag: "geoip-ru", Path: geoip}}
			o.DNS.ProxyRuleSets = []RuleSet{{Tag: "geosite-ru-blocked", Path: geosite}}
		},
		"proxy rule set in selective mode": func(o *Options) {
			o.Selective = true
			o.DNS.ProxyRuleSets = []RuleSet{{Tag: "geosite-media-ru-blocked", Path: geosite}}
		},
		"provider routing, names then addresses": func(o *Options) {
			*o = providerWith(*o, "ipifnonmatch", geosite, geoip)
		},
		"provider routing in order, IPv6 refused": func(o *Options) {
			*o = providerWith(*o, "ipondemand", geosite, geoip)
			o.RefuseIPv6 = true
			o.ExcludeLAN = true
		},
		"provider routing, no lookups, no fake IP": func(o *Options) {
			*o = providerWith(*o, "asis", geosite, geoip)
			o.DNS.FakeIP = false
		},
		"ipv6": func(o *Options) {
			o.Address6 = netip.MustParsePrefix("fdfe:dcba:9876::1/126")
		},
		"ipv6 with presets on an IPv4-only host": func(o *Options) {
			o.Address6 = DefaultAddress6
			o.DNS.DirectIPv4Only = true
			o.DNS.DirectSuffixes = []string{"ru"}
			o.DNS.DirectRuleSets = []RuleSet{{Tag: "geosite-ru", Path: geosite}}
			o.DNS.DirectIPRuleSets = []RuleSet{{Tag: "geoip-ru", Path: geoip}}
		},
		"ipv6 refused": func(o *Options) {
			o.RefuseIPv6 = true
			o.ExcludeLAN = true
			o.LANResolvers = []netip.Addr{netip.MustParseAddr("192.168.1.1")}
			o.DirectApps = []string{"qbittorrent.exe"}
			o.DNS.DirectSuffixes = []string{"ru"}
			o.DNS.DirectIPRuleSets = []RuleSet{{Tag: "geoip-ru", Path: geoip}}
		},
		"ipv6 refused, selective": func(o *Options) {
			o.RefuseIPv6 = true
			o.Selective = true
			o.DNS.ProxySuffixes = []string{"youtube.com"}
		},
		"remote hostname": func(o *Options) {
			o.DNS.Remote = "tls://dns.example:853"
		},
		"local network kept out": func(o *Options) {
			o.Address6 = DefaultAddress6
			o.ExcludeLAN = true
			o.LANResolvers = []netip.Addr{netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("172.25.192.1")}
			o.BypassAddresses = []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}
		},
		"link-local resolvers": func(o *Options) {
			o.Address6 = DefaultAddress6
			o.ExcludeLAN = true
			o.DNS.Direct = "fe80::1%eth0"
			o.LANResolvers = []netip.Addr{netip.MustParseAddr("fe80::52ff:20ff:feb4:407b"), netip.MustParseAddr("fe80::1%eth0"), netip.MustParseAddr("192.168.1.1")}
		},
		"direct DNS with the network's behind it": func(o *Options) {
			o.DNS.Direct = "https://94.140.14.14/dns-query"
			o.DNS.DirectFallback = []netip.Addr{netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("192.168.1.2")}
			o.BypassProcesses = []string{`C:\Program Files\CoreShift\cores\xray.exe`}
			o.DirectDNSProcesses = []string{`C:\Program Files\CoreShift\coreshiftd.exe`}
			o.Address6 = DefaultAddress6
			o.DNS.DirectIPv4Only = true
			o.DNS.DirectSuffixes = []string{"ru", "lan"}
			o.DNS.HomeSuffixes = []string{"su"}
			o.DNS.DirectRuleSets = []RuleSet{{Tag: "geosite-ru", Path: geosite}}
			o.Rules = []Rule{{Action: ActionDirect, Domains: []string{"bank.example"}}, {Action: ActionDirect, Set: &RuleSet{Tag: "user-geosite-ru", Path: geosite}}}
		},
		"direct DNS with the network's behind it, selective": func(o *Options) {
			o.Selective = true
			o.DNS.Direct = "tls://94.140.14.14"
			o.DNS.DirectFallback = []netip.Addr{netip.MustParseAddr("192.168.1.1")}
			o.DNS.ProxySuffixes = []string{"youtube.com"}
			o.Rules = []Rule{{Action: ActionDirect, Domains: []string{"bank.example"}}}
		},
		"cache file": func(o *Options) {
			o.CacheFile = filepath.Join(t.TempDir(), "cache.db")
		},
	}
	for name, mutate := range variants {
		t.Run(name, func(t *testing.T) {
			o := baseOptions()
			mutate(&o)
			b, err := Build(o)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, b, 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(bin, "check", "-c", path).CombinedOutput()
			if err != nil || len(out) > 0 {
				t.Errorf("sing-box check: %v\n%s\nconfig:\n%s", err, out, b)
			}
		})
	}
}

// compileRuleSet builds a binary rule set with one rule, using sing-box.
func compileRuleSet(t *testing.T, bin, rule string) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "rules.json")
	if err := os.WriteFile(src, []byte(`{"version":2,"rules":[`+rule+`]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "rules.srs")
	if b, err := exec.Command(bin, "rule-set", "compile", "-o", out, src).CombinedOutput(); err != nil {
		t.Fatalf("compile rule set: %v\n%s", err, b)
	}
	return out
}

// providerWith is o with the provider's routing of testProvider, its sets
// the files given, and some of the user's own.
func providerWith(o Options, strategy, geosite, geoip string) Options {
	o.Provider = testProvider(strategy)
	files := map[string]string{"geosite-category-ru": geosite, "geosite-google": geosite, "geoip-ru": geoip}
	fix := func(sets []RuleSet) {
		for i := range sets {
			sets[i].Path = files[sets[i].Tag]
		}
	}
	for i := range o.Provider.Rules {
		fix(o.Provider.Rules[i].Names.Sets)
		fix(o.Provider.Rules[i].IPSets)
	}
	for i := range o.Provider.DNS {
		fix(o.Provider.DNS[i].Names.Sets)
		fix(o.Provider.DNS[i].ExpectSet)
	}
	o.DNS.ProxySuffixes = []string{"user-proxy.example"}
	o.DNS.DirectSuffixes = []string{"user-direct.example"}
	o.DNS.BlockSuffixes = []string{"blocked.example"}
	o.DirectApps = []string{"qbittorrent.exe"}
	o.Rules = []Rule{{Action: ActionDirect, Domains: []string{"rule-direct.example"}}, {Action: ActionBlock, Set: &RuleSet{Tag: "user-geoip-cn", Path: geoip}, SetIP: true}}
	return o
}
