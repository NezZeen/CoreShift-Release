package subscription

import (
	"encoding/json"
	"net/netip"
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
