package core

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Every core's inbound is Shadowsocks 2022 with the key, TCP and UDP, on
// loopback: never SOCKS, which answers whoever scans the port.
func TestInboundKeyInConfigs(t *testing.T) {
	n := fixtures(t)["trojan-tcp"]
	key := Key{Method: "2022-blake3-aes-128-gcm", Password: "AAAAAAAAAAAAAAAAAAAAAA=="}
	listen := netip.MustParseAddrPort("127.0.0.1:17890")
	o := Options{Listen: listen, Key: key}

	x := decodeJSON(t, render(t, xray{}, n, o))
	in := dig(x, "inbounds", 0)
	if dig(in, "protocol") != "shadowsocks" || dig(in, "settings", "method") != key.Method ||
		dig(in, "settings", "password") != key.Password || dig(in, "settings", "network") != "tcp,udp" ||
		dig(in, "listen") != "127.0.0.1" || dig(in, "port") != float64(17890) {
		t.Errorf("xray inbound = %v", in)
	}
	s := decodeJSON(t, render(t, singBox{}, n, o))
	in = dig(s, "inbounds", 0)
	if dig(in, "type") != "shadowsocks" || dig(in, "method") != key.Method || dig(in, "password") != key.Password {
		t.Errorf("sing-box inbound = %v", in)
	}
	var m map[string]any
	if err := yaml.Unmarshal(render(t, mihomo{}, n, o), &m); err != nil {
		t.Fatal(err)
	}
	l := dig(m, "listeners", 0)
	if dig(l, "type") != "shadowsocks" || dig(l, "port") != 17890 || dig(l, "listen") != "127.0.0.1" ||
		dig(l, "cipher") != key.Method || dig(l, "password") != key.Password || dig(l, "udp") != true {
		t.Errorf("mihomo listener = %v", l)
	}
	if len(m["listeners"].([]any)) != 1 {
		t.Errorf("mihomo listeners = %v", m["listeners"])
	}
	for _, k := range []string{"socks-port", "mixed-port", "port"} {
		if _, open := m[k]; open {
			t.Errorf("mihomo also opens %s", k)
		}
	}

	// Without a key, a random one: never an open inbound.
	x = decodeJSON(t, render(t, xray{}, n, Options{Listen: listen}))
	if p, _ := dig(x, "inbounds", 0, "settings", "password").(string); p == "" {
		t.Errorf("xray inbound = %v", dig(x, "inbounds", 0))
	}
}

func TestKeysStayOutOfPrints(t *testing.T) {
	a := NewSOCKSAuth()
	if len(a.User) != 16 || len(a.Pass) != 32 || a == NewSOCKSAuth() {
		t.Fatalf("credentials %d/%d characters", len(a.User), len(a.Pass))
	}
	k := NewKey()
	if !k.Set() || k == NewKey() {
		t.Fatal("no random key")
	}
	in := Inbound{Addr: netip.MustParseAddrPort("127.0.0.1:1"), Key: k}
	for _, s := range []string{fmt.Sprint(a), fmt.Sprintf("%+v", a), fmt.Sprintf("%#v", a), fmt.Sprintf("%v", Options{Key: k}),
		fmt.Sprint(k), fmt.Sprintf("%#v", k), fmt.Sprint(in), fmt.Sprintf("%+v", in)} {
		if strings.Contains(s, a.Pass) || strings.Contains(s, a.User) || strings.Contains(s, k.Password) {
			t.Errorf("printed: %s", s)
		}
	}
	u := a.ProxyURL(netip.MustParseAddrPort("127.0.0.1:1"))
	if u.User.Username() != a.User || u.Host != "127.0.0.1:1" || u.Scheme != "socks5" {
		t.Errorf("proxy URL %s", u.Redacted())
	}
	if u := (SOCKSAuth{}).ProxyURL(netip.MustParseAddrPort("127.0.0.1:1")); u.User != nil {
		t.Error("credentials without any")
	}
	back, ok := InboundOf(in.URL())
	if !ok || back != in {
		t.Errorf("inbound URL read back as %v, %v", back, ok)
	}
	if _, ok := InboundOf(u); ok {
		t.Error("a SOCKS URL read as an inbound")
	}
}

// No core opens an API of its own: Xray's stats service takes no secret,
// and any program on the device could read it. The traffic is counted in
// front of the cores (socksgate).
func TestCoresOpenNoAPI(t *testing.T) {
	o := Options{Listen: netip.MustParseAddrPort("127.0.0.1:23456"), Key: NewKey()}
	for name, n := range fixtures(t) {
		for _, a := range Adapters() {
			if a.Supports(&n) != nil {
				continue
			}
			cfg := string(render(t, a, n, o))
			for _, key := range []string{`"api"`, `"stats"`, "clash_api", "external-controller", "external_controller"} {
				if strings.Contains(cfg, key) {
					t.Errorf("%s, %s: %s in the config", name, a.Kind(), key)
				}
			}
		}
	}
}
