package subscription

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func routingFixture(t *testing.T) Result {
	t.Helper()
	body, err := os.ReadFile("testdata/xray_routing.json")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestXrayRoutingIsKeptFromTheFirstConfigWithRules(t *testing.T) {
	res := routingFixture(t)
	rt := res.Routing
	if rt == nil || len(res.Nodes) != 2 {
		t.Fatalf("routing %v, nodes %d", rt, len(res.Nodes))
	}
	if rt.Strategy != "ipifnonmatch" {
		t.Errorf("strategy %q", rt.Strategy)
	}
	for _, r := range rt.Rules {
		if slices.Contains(r.Domains, "domain:b-only.example") {
			t.Error("the second config's rules were taken")
		}
	}
	// 9 rules: the source matcher, the unknown outbound and the attribute
	// category (nothing left to match by) are skipped.
	if len(rt.Rules) != 6 || rt.Skipped != 3 {
		t.Fatalf("rules %d, skipped %d: %v", len(rt.Rules), rt.Skipped, rt.Notes)
	}
	proxy, direct, block := rt.Counts()
	if proxy != 2 || direct != 2 || block != 2 {
		t.Errorf("proxy %d, direct %d, block %d", proxy, direct, block)
	}
	if rt.SkippedItems != 1 { // ext:
		t.Errorf("skipped items %d", rt.SkippedItems)
	}
}

func TestXrayRoutingRulesKeepTheirOrderAndMatchers(t *testing.T) {
	rt := routingFixture(t).Routing
	r := rt.Rules
	if r[0].Action != RouteBlock || !slices.Equal(r[0].Protocol, []string{"bittorrent"}) {
		t.Errorf("rule 1: %+v", r[0])
	}
	want := []string{"geosite:category-ru", "domain:site.example", "full:www.full.example", "keyword:ads", `regexp:^cdn[0-9]+\.ex\.example$`}
	if r[1].Action != RouteDirect || !slices.Equal(r[1].Domains, want) {
		t.Errorf("rule 2: %+v", r[1])
	}
	if !slices.Equal(r[2].IPs, []string{"geoip:ru", "geoip:private", "192.0.2.0/24", "198.51.100.7/32"}) {
		t.Errorf("rule 3: %+v", r[2])
	}
	// A bare word is a substring in Xray.
	if r[3].Action != RouteProxy || !slices.Equal(r[3].Domains, []string{"geosite:google", "keyword:plainword"}) {
		t.Errorf("rule 4: %+v", r[3])
	}
	if r[4].Port != "25,1000-2000" || !slices.Equal(r[4].Network, []string{"tcp"}) || r[4].Action != RouteBlock {
		t.Errorf("rule 5: %+v", r[4])
	}
	// A balancer is the VPN; the inbound tag is of no matter.
	if r[5].Action != RouteProxy || !slices.Equal(r[5].Domains, []string{"geosite:youtube"}) {
		t.Errorf("rule 6: %+v", r[5])
	}
}

func TestXrayRoutingDNSKeepsServersWithTheirNames(t *testing.T) {
	rt := routingFixture(t).Routing
	if len(rt.DNS) != 3 {
		t.Fatalf("dns %+v", rt.DNS)
	}
	d := rt.DNS[1]
	if d.Address != "203.0.113.53" || len(d.Domains) != 2 || !slices.Equal(d.ExpectIPs, []string{"geoip:ru"}) {
		t.Errorf("dns %+v", d)
	}
}

func TestXrayRoutingNotesNameNoPanelData(t *testing.T) {
	for _, n := range routingFixture(t).Routing.Notes {
		if strings.Contains(n, "example") {
			t.Errorf("note %q carries what the panel wrote", n)
		}
	}
}

func TestXrayWithoutRoutingHasNone(t *testing.T) {
	res, err := Parse([]byte(`{"remarks":"S","outbounds":[{"tag":"proxy","protocol":"vless","settings":{"address":"a.example","port":443,"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}}]}`))
	if err != nil || res.Routing != nil {
		t.Fatalf("%v %v", err, res.Routing)
	}
	// Rules of an empty list, or none, are no routing either.
	res, _ = Parse([]byte(`{"remarks":"S","routing":{"rules":[]},"outbounds":[{"tag":"proxy","protocol":"vless","settings":{"address":"a.example","port":443,"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}}]}`))
	if res.Routing != nil {
		t.Fatalf("%v", res.Routing)
	}
}

func TestXrayRoutingNeverWidensARule(t *testing.T) {
	cases := map[string]string{
		"user":         `{"type":"field","user":["x@example"],"domain":["domain:a.example"],"outboundTag":"direct"}`,
		"bad network":  `{"type":"field","network":"icmp","domain":["domain:a.example"],"outboundTag":"direct"}`,
		"bad port":     `{"type":"field","port":"http","outboundTag":"direct"}`,
		"all ext":      `{"type":"field","domain":["ext:a.dat:b"],"outboundTag":"direct"}`,
		"unknown prot": `{"type":"field","protocol":["smtp"],"outboundTag":"direct"}`,
		"negated geo":  `{"type":"field","ip":["geoip:!ru"],"outboundTag":"direct"}`,
	}
	for name, rule := range cases {
		body := `{"remarks":"S","routing":{"rules":[` + rule + `,{"type":"field","domain":["domain:ok.example"],"outboundTag":"proxy"}]},"outbounds":[{"tag":"proxy","protocol":"vless","settings":{"address":"a.example","port":443,"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}}]}`
		res, err := Parse([]byte(body))
		if err != nil || res.Routing == nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(res.Routing.Rules) != 1 || res.Routing.Skipped != 1 {
			t.Errorf("%s: rules %+v, skipped %d", name, res.Routing.Rules, res.Routing.Skipped)
		}
	}
}
