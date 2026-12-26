package core

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

)

func decodeObj(t *testing.T, b []byte) obj {
	t.Helper()
	var m obj
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	return m
}

func TestOutboundIsWhatRenderPuts(t *testing.T) {
	fx := fixtures(t)
	for name, n := range fx {
		for _, k := range []Kind{Xray, SingBox} {
			a, _ := ByKind(k)
			if a.Supports(&n) != nil {
				continue
			}
			out, err := Outbound(k, &n)
			if err != nil {
				t.Fatalf("%s %s: %v", name, k, err)
			}
			if _, err := ParseOutbound(out); err != nil {
				t.Errorf("%s %s: what the core makes is refused: %v", name, k, err)
			}
			cfg, err := a.Render(&n, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(cfg), strings.TrimSpace(strings.Split(string(out), "\n")[1])) {
				t.Errorf("%s %s: the config lacks the outbound's first field", name, k)
			}
		}
	}
	if _, err := Outbound(Mihomo, ptr(fx["trojan-tcp"])); !errors.Is(err, ErrNotEditable) {
		t.Errorf("mihomo: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestOverrideReplacesOutbound(t *testing.T) {
	n := fixtures(t)["trojan-tcp"]
	for _, k := range []Kind{Xray, SingBox} {
		a, _ := ByKind(k)
		out, _ := Outbound(k, &n)
		m := decodeObj(t, out)
		m["marker"] = "mine-" + string(k)
		edited, _ := json.Marshal(m)
		n2 := n
		n2.Override = map[string]json.RawMessage{string(k): edited}
		cfg, err := a.Render(&n2, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(cfg), "mine-"+string(k)) {
			t.Errorf("%s: the edit is not in the config:\n%s", k, cfg)
		}
		// The other core is not touched.
		other := SingBox
		if k == SingBox {
			other = Xray
		}
		oa, _ := ByKind(other)
		cfg, _ = oa.Render(&n2, Options{})
		if strings.Contains(string(cfg), "mine-") {
			t.Errorf("%s edit leaked into %s", k, other)
		}
	}
}

// The resolved address and the fragment of a connection reach the user's
// outbound when the user left those fields as they were.
func TestOverrideKeepsConnectionOptions(t *testing.T) {
	n := fixtures(t)["trojan-tcp"]
	n.Server = "srv.example.com"
	tls := *n.TLS
	tls.ServerName = ""
	n.TLS = &tls
	out, _ := Outbound(Xray, &n)
	m := decodeObj(t, out)
	m["marker"] = "mine"
	edited, _ := json.Marshal(m)
	n.Override = map[string]json.RawMessage{"xray": edited}
	cfg, err := xray{}.Render(&n, Options{ServerAddr: "198.51.100.7", Fragment: true, Version: "26.3.27"})
	if err != nil {
		t.Fatal(err)
	}
	got := string(cfg)
	for _, want := range []string{"mine", `"address": "198.51.100.7"`, "finalmask", `"serverName": "srv.example.com"`} {
		if !strings.Contains(got, want) {
			t.Errorf("config lacks %s:\n%s", want, got)
		}
	}
	// An address the user changed is theirs.
	m["settings"].(obj)["address"] = "203.0.113.99"
	edited, _ = json.Marshal(m)
	n.Override["xray"] = edited
	cfg, _ = xray{}.Render(&n, Options{ServerAddr: "198.51.100.7"})
	if !strings.Contains(string(cfg), "203.0.113.99") || strings.Contains(string(cfg), "198.51.100.7") {
		t.Errorf("the user's address was replaced:\n%s", cfg)
	}
}

func TestParseOutboundErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		line int
	}{
		"empty":     {"  ", 1},
		"syntax":    {"{\n  \"tag\": \"proxy\",\n  \"a\": ,\n}", 3},
		"unclosed":  {"{\n \"tag\": \"proxy\",\n \"a\": 1", 3},
		"array":     {`[1,2]`, 1},
		"number":    {`5`, 1},
		"trailing":  {"{\"tag\":\"proxy\"}\n\n{}", 3},
		"tag gone":  {"{\n\"protocol\": \"vless\"\n}", 1},
		"tag moved": {"{\n\"protocol\": \"vless\",\n\"tag\": \"other\"\n}", 3},
	} {
		_, err := ParseOutbound([]byte(tc.text))
		var oe *OutboundError
		if !errors.As(err, &oe) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if oe.Line != tc.line {
			t.Errorf("%s: line %d, want %d (%v)", name, oe.Line, tc.line, err)
		}
	}
	if _, err := ParseOutbound([]byte(`{"tag":"proxy","n":12345678901234567890}`)); err != nil {
		t.Errorf("a valid outbound: %v", err)
	}
}

func TestCompatiblePinsEditedCore(t *testing.T) {
	n := fixtures(t)["trojan-tcp"]
	prio := []Kind{Xray, SingBox, Mihomo}
	if got := Compatible(&n, prio); !slices.Equal(got, prio) {
		t.Fatalf("plain: %v", got)
	}
	n.Override = map[string]json.RawMessage{"sing-box": json.RawMessage(`{"tag":"proxy"}`)}
	if got := Compatible(&n, prio); !slices.Equal(got, []Kind{SingBox}) {
		t.Errorf("edited for sing-box: %v", got)
	}
	// Not installed: the chain is what is there.
	if got := Compatible(&n, []Kind{Xray}); !slices.Equal(got, []Kind{Xray}) {
		t.Errorf("sing-box missing: %v", got)
	}
}

func TestMaskInboundsHidesTheEnginesKey(t *testing.T) {
	n := fixtures(t)["vless-reality-vision"]
	key := NewKey()
	for _, k := range []Kind{Xray, SingBox} {
		a, _ := ByKind(k)
		cfg, err := a.Render(&n, Options{Key: key, Listen: netip.MustParseAddrPort("127.0.0.1:17999")})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(cfg), key.Password) {
			t.Fatal("the test needs the key in the config")
		}
		masked, err := MaskInbounds(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(masked), key.Password) {
			t.Errorf("%s: the key is shown:\n%s", k, masked)
		}
		if !strings.Contains(string(masked), "********") || !strings.Contains(string(masked), testUUID) {
			t.Errorf("%s: the mask hides too much or too little:\n%s", k, masked)
		}
	}
}

// A panel's own Hysteria2 outbound (node.Node.Native) is what Xray runs and
// what the JSON editor starts from; a run changes only the address in it.
// It is not part of the server's fingerprint.
func TestPanelOutboundRunsAsWritten(t *testing.T) {
	n := fixturesWithEdits(t)["hy2-panel"]
	cfg, err := xray{}.Render(&n, Options{ServerAddr: "198.51.100.7", Version: "26.11.9"})
	if err != nil {
		t.Fatal(err)
	}
	got := string(cfg)
	for _, want := range []string{`"udphop"`, `"intervalRemote"`, `"20-40"`, `"salamander"`, `"address": "198.51.100.7"`, `"h3"`} {
		if !strings.Contains(got, want) {
			t.Errorf("config lacks %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "203.0.113.10") {
		t.Errorf("the server's name or address stayed besides the resolved one:\n%s", got)
	}
	shown, _ := Outbound(Xray, &n)
	if !strings.Contains(string(shown), `"udphop"`) {
		t.Errorf("the editor does not start from the panel's outbound:\n%s", shown)
	}
	plain := fixtures(t)["hy2"]
	if n.Fingerprint() != plain.Fingerprint() {
		t.Error("the panel's outbound changed the server's fingerprint")
	}
	// An Xray known to be older than the panel's flat settings keeps
	// CoreShift's own outbound.
	old, err := xray{}.Render(&n, Options{Version: "26.3.27"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(old), `"udphop"`) {
		t.Errorf("an old Xray got the panel's outbound:\n%s", old)
	}
}
