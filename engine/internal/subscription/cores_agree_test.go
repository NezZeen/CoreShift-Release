package subscription

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/node"
)

// The same node must mean the same to every core that takes it: a switch
// of cores that changes what the server sees only gets in the way.

var agreeOpts = core.Options{Listen: netip.MustParseAddrPort("127.0.0.1:20000")}

// proxyOf renders n for k and returns its outbound (proxy for mihomo).
func proxyOf(t *testing.T, k core.Kind, n node.Node) map[string]any {
	t.Helper()
	a, _ := core.ByKind(k)
	b, err := a.Render(&n, agreeOpts)
	if err != nil {
		t.Fatalf("%s: %v", k, err)
	}
	var m map[string]any
	if k == core.Mihomo {
		err = yaml.Unmarshal(b, &m)
	} else {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		t.Fatalf("%s: %v", k, err)
	}
	list, _ := m["outbounds"].([]any)
	if k == core.Mihomo {
		list, _ = m["proxies"].([]any)
	}
	if len(list) == 0 {
		t.Fatalf("%s: no outbound\n%s", k, b)
	}
	p, _ := list[0].(map[string]any)
	return p
}

func onlyNode(t *testing.T, src string) node.Node {
	t.Helper()
	res, err := Parse([]byte(src))
	if err != nil || len(res.Nodes) != 1 {
		t.Fatalf("parse: %v, %+v", err, res)
	}
	return res.Nodes[0]
}

// "Salamander" as some panels write it is salamander to every core, from
// every format.
func TestHysteria2ObfsAnyCase(t *testing.T) {
	for name, src := range map[string]string{
		"link":     "hysteria2://pw@203.0.113.5:443?obfs=Salamander&obfs-password=x&sni=h.example.com#hy",
		"clash":    "proxies:\n  - {name: hy, type: hysteria2, server: 203.0.113.5, port: 443, password: pw, sni: h.example.com, obfs: Salamander, obfs-password: x}\n",
		"sing-box": `{"outbounds":[{"type":"hysteria2","tag":"hy","server":"203.0.113.5","server_port":443,"password":"pw","obfs":{"type":"SALAMANDER","password":"x"},"tls":{"enabled":true,"server_name":"h.example.com"}}]}`,
	} {
		n := onlyNode(t, src)
		if n.Hysteria2 == nil || n.Hysteria2.Obfs != "salamander" {
			t.Errorf("%s: parsed %+v", name, n.Hysteria2)
			continue
		}
		if o := proxyOf(t, core.SingBox, n)["obfs"].(map[string]any)["type"]; o != "salamander" {
			t.Errorf("%s: sing-box obfs %v", name, o)
		}
		if o := proxyOf(t, core.Mihomo, n)["obfs"]; o != "salamander" {
			t.Errorf("%s: mihomo obfs %v", name, o)
		}
		proxyOf(t, core.Xray, n) // renders
	}
	// A node saved before, with the capital letter, renders all the same.
	n := onlyNode(t, "hysteria2://pw@203.0.113.5:443?obfs=salamander&obfs-password=x&sni=h.example.com#hy")
	n.Hysteria2.Obfs = "Salamander"
	for _, k := range []core.Kind{core.Xray, core.SingBox, core.Mihomo} {
		proxyOf(t, k, n)
	}
}

// Port hopping from a Clash file, with spaces or slashes, is one spec for
// every core.
func TestHysteria2ClashPortsNormalized(t *testing.T) {
	for spec, want := range map[string]struct {
		ports   string
		singBox []any
	}{
		"443, 20000 - 30000": {"443,20000-30000", []any{"443:443", "20000:30000"}},
		"20000-30000/40000":  {"20000-30000,40000", []any{"20000:30000", "40000:40000"}},
	} {
		n := onlyNode(t, "proxies:\n  - {name: hy, type: hysteria2, server: 203.0.113.5, port: 443, password: pw, sni: h.example.com, ports: \""+spec+"\"}\n")
		if n.Hysteria2 == nil || n.Hysteria2.Ports != want.ports {
			t.Errorf("%q: parsed %+v", spec, n.Hysteria2)
			continue
		}
		if got, _ := json.Marshal(proxyOf(t, core.SingBox, n)["server_ports"]); string(got) != mustJSON(want.singBox) {
			t.Errorf("%q: sing-box %s", spec, got)
		}
		if got := proxyOf(t, core.Mihomo, n)["ports"]; got != want.ports {
			t.Errorf("%q: mihomo %v", spec, got)
		}
		proxyOf(t, core.Xray, n)
	}
	// A spec no core takes is said as the subscription is read, not when
	// sing-box starts.
	if _, err := parseOne(t, "proxies:\n  - {name: hy, type: hysteria2, server: 203.0.113.5, port: 443, password: pw, ports: \"30000-20000\"}\n"); err == nil {
		t.Error("a broken range was taken")
	}
	// Stored before: sing-box normalizes it itself.
	n := onlyNode(t, "hysteria2://pw@203.0.113.5:443?sni=h.example.com#hy")
	n.Hysteria2 = &node.Hysteria2Options{Ports: "443, 20000 - 30000"}
	if got, _ := json.Marshal(proxyOf(t, core.SingBox, n)["server_ports"]); string(got) != `["443:443","20000:30000"]` {
		t.Errorf("stored spec: sing-box %s", got)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// REALITY: no core sends the link's ALPN (Xray has none for it), so the
// handshake stays the fingerprint's whichever core runs.
func TestRealityALPNTheSameOnEveryCore(t *testing.T) {
	n, err := ParseLink("vless://11111111-2222-3333-4444-555555555555@203.0.113.5:443?type=tcp&security=reality&pbk=" +
		"SZd6iXtk5ewQXzhwURhdyqovS6ITH4jqsWbUe0pnk2U&sid=ab&spx=%2Fspider&sni=www.example.com&fp=firefox&alpn=h2&flow=xtls-rprx-vision#r")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(proxyOf(t, core.Xray, n)); strings.Contains(string(b), "alpn") {
		t.Errorf("xray: %s", b)
	}
	if tls, _ := proxyOf(t, core.SingBox, n)["tls"].(map[string]any); tls == nil || tls["alpn"] != nil || tls["reality"] == nil {
		t.Errorf("sing-box tls: %v", tls)
	}
	if p := proxyOf(t, core.Mihomo, n); p["alpn"] != nil || p["reality-opts"] == nil {
		t.Errorf("mihomo: %v", p)
	}
	// Plain TLS keeps it everywhere.
	n, _ = ParseLink("vless://11111111-2222-3333-4444-555555555555@203.0.113.5:443?type=ws&security=tls&sni=s.example.com&alpn=h2")
	if tls, _ := proxyOf(t, core.SingBox, n)["tls"].(map[string]any); tls["alpn"] == nil {
		t.Errorf("sing-box tls without REALITY: %v", tls)
	}
	if p := proxyOf(t, core.Mihomo, n); p["alpn"] == nil {
		t.Errorf("mihomo without REALITY: %v", p)
	}
}

// obfs-local without a mode is HTTP obfuscation, its default, on both
// cores that run it; mihomo would not even start with an empty mode.
func TestSSObfsWithoutModeIsHTTP(t *testing.T) {
	for _, link := range []string{
		"ss://YWVzLTI1Ni1nY206cGFzcw@203.0.113.5:8388?plugin=obfs-local%3Bobfs-host%3Dexample.com#ss",
		"ss://YWVzLTI1Ni1nY206cGFzcw@203.0.113.5:8388?plugin=obfs-local%3Bobfs%3D%3Bobfs-host%3Dexample.com#ss",
	} {
		n, err := ParseLink(link)
		if err != nil {
			t.Fatal(err)
		}
		if got := proxyOf(t, core.SingBox, n)["plugin_opts"]; got != "obfs=http;obfs-host=example.com" {
			t.Errorf("%s: sing-box plugin_opts %q", link, got)
		}
		opts, _ := proxyOf(t, core.Mihomo, n)["plugin-opts"].(map[string]any)
		if opts["mode"] != "http" || opts["host"] != "example.com" {
			t.Errorf("%s: mihomo plugin-opts %v", link, opts)
		}
	}
	// A mode given stays.
	n, _ := ParseLink("ss://YWVzLTI1Ni1nY206cGFzcw@203.0.113.5:8388?plugin=obfs-local%3Bobfs%3Dtls%3Bobfs-host%3Dexample.com#ss")
	if got := proxyOf(t, core.SingBox, n)["plugin_opts"]; got != "obfs=tls;obfs-host=example.com" {
		t.Errorf("sing-box plugin_opts %q", got)
	}
}
