package core

import "testing"

func TestAtLeast(t *testing.T) {
	for _, c := range []struct {
		v, min string
		want   bool
	}{
		{"26.3.27", "26.3.27", true}, {"26.11.9", "26.3.27", true}, {"v26.3.27", "26.3.27", true},
		{"26.3.26", "26.3.27", false}, {"25.12.8", "26.3.27", false}, {"26.3", "26.3.27", false},
		{"", "26.3.27", false}, {"dev", "26.3.27", false}, {"26.3.27-rc1", "26.3.27", true},
	} {
		if got := AtLeast(c.v, c.min); got != c.want {
			t.Errorf("AtLeast(%q, %q) = %v", c.v, c.min, got)
		}
	}
}

// An Xray with finalmask cuts the ClientHello in the proxy's own stream;
// an older one, or one whose version is not known, through a freedom
// outbound as before.
func TestXrayFragmentForm(t *testing.T) {
	n := fixtures(t)["vless-reality-vision"]
	cfg := decodeJSON(t, render(t, xray{}, n, Options{Fragment: true, Version: "26.11.9"}))
	if f := dig(cfg, "outbounds", 0, "streamSettings", "finalmask", "tcp", 0); dig(f, "type") != "fragment" ||
		dig(f, "settings", "packets") != "tlshello" || dig(f, "settings", "length") != "100-200" || dig(f, "settings", "delay") != "10-20" {
		t.Errorf("finalmask = %v", f)
	}
	if d := dig(cfg, "outbounds", 0, "streamSettings", "sockopt"); d != nil {
		t.Errorf("sockopt = %v, want none", d)
	}
	if outs := dig(cfg, "outbounds").([]any); len(outs) != 2 {
		t.Errorf("outbounds = %v, want the proxy and direct", outs)
	}
	for _, v := range []string{"", "25.12.8"} {
		cfg := decodeJSON(t, render(t, xray{}, n, Options{Fragment: true, Version: v}))
		if dig(cfg, "outbounds", 0, "streamSettings", "finalmask") != nil ||
			dig(cfg, "outbounds", 0, "streamSettings", "sockopt", "dialerProxy") != "fragment" ||
			dig(cfg, "outbounds", 2, "settings", "fragment", "packets") != "tlshello" {
			t.Errorf("version %q: outbounds = %v", v, dig(cfg, "outbounds"))
		}
	}
}
