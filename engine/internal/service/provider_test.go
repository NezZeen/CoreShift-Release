package service

import (
	"context"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"coreshift/engine/internal/node"
	"coreshift/engine/internal/store"
	"coreshift/engine/internal/tunlayer"
)

const providerFixture = "../subscription/testdata/xray_routing.json"

func providerStore(t *testing.T, content string) (*Service, *store.Store, store.Subscription) {
	t.Helper()
	st, err := OpenStore(t.TempDir(), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := st.Add(context.Background(), store.AddRequest{Content: content})
	if err != nil {
		t.Fatal(err)
	}
	return &Service{cfg: Config{Store: st}}, st, sub
}

func fixtureBody(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(providerFixture)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestProviderAppliesToItsSubscriptionsTUNOnly(t *testing.T) {
	svc, st, sub := providerStore(t, fixtureBody(t))
	n := sub.Nodes[0]
	tun := Options{TUN: true}
	if svc.providerOf(n, tun) == nil {
		t.Fatal("the provider's routing is not applied by default")
	}
	if v := providerSummary(&sub); v == nil || !v.Enabled || v.Rules != 6 || v.Direct != 2 || v.Proxy != 2 || v.Block != 2 || v.Skipped != 3 {
		t.Errorf("view %+v", v)
	}
	if svc.providerOf(n, Options{TUN: true, Selective: true}) != nil {
		t.Error("applied with only the listed going through the VPN")
	}
	if svc.providerOf(n, Options{TUN: false}) != nil {
		t.Error("applied without the TUN layer, where the cores send everything to the server")
	}
	off := false
	if _, err := st.Edit(context.Background(), sub.ID, store.Edit{ProviderRouting: &off}); err != nil {
		t.Fatal(err)
	}
	if svc.providerOf(n, tun) != nil {
		t.Error("applied after the user turned it off")
	}
	if got, _ := st.Subscription(sub.ID); !got.ProviderOff || got.Provider == nil || providerSummary(&got).Enabled {
		t.Error("the rules are not kept for turning them on again")
	}
	if svc.providerKey(n, tun) != "" {
		t.Error("key of a routing that is off")
	}
	on := true
	if _, err := st.Edit(context.Background(), sub.ID, store.Edit{ProviderRouting: &on}); err != nil {
		t.Fatal(err)
	}
	if svc.providerKey(n, tun) == "" {
		t.Error("no key of a routing that is on")
	}
}

func TestSubscriptionWithoutRoutingKeepsTheUsersRouting(t *testing.T) {
	svc, _, sub := providerStore(t, "vless://11111111-1111-4111-8111-111111111111@a.example:443?security=tls&sni=a.example#A")
	if sub.Provider != nil || providerSummary(&sub) != nil {
		t.Fatalf("provider %+v", sub.Provider)
	}
	if svc.providerOf(sub.Nodes[0], Options{TUN: true}) != nil {
		t.Error("a provider from nowhere")
	}
	if svc.providerOf(node.Node{Server: "other.example", Port: 1}, Options{TUN: true}) != nil {
		t.Error("a provider for a server of no subscription")
	}
}

func TestProviderMarksARunningConnectionPending(t *testing.T) {
	svc, st, sub := providerStore(t, fixtureBody(t))
	n := sub.Nodes[0]
	svc.hub = newHub()
	svc.status.State = Connected
	svc.lastNode, svc.hasLast, svc.connOpts = n, true, Options{TUN: true}
	svc.connProvider = svc.providerKey(n, svc.connOpts)
	svc.noteProvider(store.Change{What: "subscription-updated"})
	if svc.providerPending {
		t.Fatal("pending with nothing changed")
	}
	off := false
	if _, err := st.Edit(context.Background(), sub.ID, store.Edit{ProviderRouting: &off}); err != nil {
		t.Fatal(err)
	}
	svc.noteProvider(store.Change{What: "subscription-updated"})
	if !svc.providerPending {
		t.Error("the connection does not know the routing changed")
	}
}

// providerCases are connections and what the provider's routing, with the
// user's own lists above it, does with them.
func TestProviderRoutingDecidesConnections(t *testing.T) {
	src := newSource(t)
	src.set("/srs/geosite-category-ru.srs", namesSet(t, "ru-site.example"))
	src.set("/srs/geosite-google.srs", namesSet(t, "google.com"))
	src.set("/srs/geoip-ru.srs", addrSet(t, "77.88.0.0/18"))
	rig := geoRig(t, src)
	_, _, sub := providerStore(t, fixtureBody(t))
	o := Options{
		TUN: true, ProxyDomains: []string{"user-proxy.example"}, BlockDomains: []string{"blocked.example"},
		Geo: store.GeoSource{Source: store.GeoCustom, GeositeURL: src.URL + "/srs/geosite-{name}.srs", GeoIPURL: src.URL + "/srs/geoip-{name}.srs"},
	}.withDefaults()
	o.Selective = false

	prov, lost := rig.providerSets(context.Background(), o, sub.Provider, nil)
	// The youtube category has no file: its rule goes, and no rule is widened.
	if !slices.Equal(lost.names, []string{"geosite:youtube"}) {
		t.Errorf("lost %v", lost.names)
	}
	if len(prov.Rules) != 5 {
		t.Fatalf("rules %d", len(prov.Rules))
	}
	if len(prov.DNS) != 2 { // the two with names that go direct; the one to https is of no use
		t.Fatalf("dns %+v", prov.DNS)
	}
	if got := prov.DNS[0]; got.Address != netip.MustParseAddr("203.0.113.53") || len(got.ExpectSet) != 1 || len(got.Names.Sets) != 1 {
		t.Errorf("dns %+v", got)
	}

	opts := tunlayer.Options{
		Upstream: netip.MustParseAddrPort("127.0.0.1:17890"), StrictRoute: true,
		DNS: tunlayer.DNSOptions{Remote: o.DNS.Remote, Direct: "192.168.1.1", FakeIP: true},
	}
	applyRouting(&opts, o, geoRouting{})
	without := newRouter(t, opts, nil, nil)
	opts.Provider = prov
	sets := map[string]func(string, netip.Addr) bool{
		"user-geosite-category-ru": func(d string, _ netip.Addr) bool { return suffixMatch(d, []string{"ru-site.example"}) },
		"user-geosite-google":      func(d string, _ netip.Addr) bool { return suffixMatch(d, []string{"google.com"}) },
		"user-geoip-ru": func(_ string, ip netip.Addr) bool {
			return ip.IsValid() && netip.MustParsePrefix("77.88.0.0/18").Contains(ip)
		},
	}
	lookup := func(_, d string) netip.Addr {
		if d == "resolves-ru.example" {
			return russianIP
		}
		return foreignIP
	}
	r := newRouter(t, opts, sets, lookup)
	tcp := func(c conn) conn { c.network = "tcp"; return c }
	for _, c := range []routeCase{
		{"set of names", tcp(byName("ru-site.example")), "direct"},
		{"a suffix", tcp(byName("www.site.example")), "direct"},
		{"a whole name", tcp(byName("www.full.example")), "direct"},
		{"a whole name only: not its subdomain", tcp(byName("x.www.full.example")), "proxy"},
		{"a part of a name", tcp(byName("my-ads-here.example")), "direct"},
		{"a pattern", tcp(byName("cdn7.ex.example")), "direct"},
		{"a bare word is a part of a name", tcp(byName("a-plainword-b.test")), "proxy"},
		{"through the VPN by name", tcp(byName("google.com")), "proxy"},
		{"a name that lands in the country's addresses", tcp(byName("resolves-ru.example")), "direct"},
		{"a name that lands abroad", tcp(byName("elsewhere.example")), "proxy"},
		{"an address in the subnet", tcp(conn{ip: netip.MustParseAddr("192.0.2.5"), port: 443}), "direct"},
		{"a private address", tcp(conn{ip: netip.MustParseAddr("10.9.9.9"), port: 443}), "direct"},
		{"an address of the country", tcp(conn{ip: russianIP, port: 443}), "direct"},
		{"an address abroad", tcp(conn{ip: foreignIP, port: 443}), "proxy"},
		{"torrents", tcp(conn{ip: foreignIP, port: 6881, protocol: "bittorrent"}), "reject"},
		{"torrents win over a name that goes direct", tcp(conn{domain: "ru-site.example", fakeIP: true, port: 6881, protocol: "bittorrent"}), "reject"},
		{"mail port", tcp(conn{ip: foreignIP, port: 25}), "reject"},
		{"a port in the range", tcp(conn{ip: foreignIP, port: 1500}), "reject"},
		{"a port out of it", tcp(conn{ip: foreignIP, port: 26}), "proxy"},
		{"the mail port on UDP", conn{ip: foreignIP, port: 25, network: "udp"}, "proxy"},
		{"the user's proxy list wins over a direct name", tcp(byName("user-proxy.example")), "proxy"},
		{"the user's block list wins", tcp(byName("blocked.example")), "reject"},
	} {
		if got := r.route(t, c.c); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// With the provider off the connections take the user's own routing:
	// everything through the VPN but what the user's lists say.
	for _, c := range []routeCase{
		{"off: a name direct by the provider", tcp(byName("ru-site.example")), "proxy"},
		{"off: torrents", tcp(conn{ip: foreignIP, port: 6881, protocol: "bittorrent"}), "proxy"},
		{"off: the user's block list", tcp(byName("blocked.example")), "reject"},
	} {
		if got := without.route(t, c.c); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestProviderSetsWaitAtMostTheUsualWhile(t *testing.T) {
	src := newSource(t) // no sets at all
	rig := geoRig(t, src)
	_, _, sub := providerStore(t, fixtureBody(t))
	o := Options{TUN: true, Geo: store.GeoSource{Source: store.GeoCustom, GeositeURL: src.URL + "/srs/geosite-{name}.srs", GeoIPURL: src.URL + "/srs/geoip-{name}.srs"}}.withDefaults()
	defer func(w time.Duration) { setsWait = w }(setsWait)
	setsWait = 300 * time.Millisecond
	start := time.Now()
	prov, lost := rig.providerSets(context.Background(), o, sub.Provider, nil)
	if time.Since(start) > 5*time.Second {
		t.Error("connecting waited for the sets")
	}
	// The rules keep their other entries (suffixes, subnets, a part of a
	// name); only the one with nothing but a category goes.
	if len(lost.names) != 4 || len(prov.Rules) != 5 {
		t.Errorf("lost %v, rules %d", lost.names, len(prov.Rules))
	}
}
