package subscription

import (
	"errors"
	"strings"
	"testing"

	"coreshift/engine/internal/node"
)

// Regression cases from the round 6 corpus: bad entries a provider may send
// must be skipped with a reason, never crash or poison the rest.

func TestHysteria2Ports(t *testing.T) {
	ok := []struct {
		link       string
		port       uint16
		hop, error string
	}{
		{link: "hy2://pw@h.example.com:443#x", port: 443},
		{link: "hy2://pw@h.example.com?sni=h.com#x", port: 443},  // URI default
		{link: "hy2://pw@h.example.com:/?sni=h.com#x", port: 443}, // empty port
		{link: "hy2://pw@h.example.com:443,20000-30000#x", port: 443, hop: "443,20000-30000"},
		{link: "hy2://pw@h.example.com:20000-30000#x", port: 20000, hop: "20000-30000"},
		{link: "hy2://pw@h.example.com:443?mport=1000-2000,3000#x", port: 443, hop: "1000-2000,3000"},
		{link: "hysteria2://pw@[2001:db8::1]:443?obfs=salamander&obfs-password=o#x", port: 443},
	}
	for _, c := range ok {
		n, err := ParseLink(c.link)
		if err != nil {
			t.Errorf("%s: %v", c.link, err)
			continue
		}
		hop := ""
		if n.Hysteria2 != nil {
			hop = n.Hysteria2.Ports
		}
		if n.Port != c.port || hop != c.hop {
			t.Errorf("%s: port %d hop %q, want %d %q", c.link, n.Port, hop, c.port, c.hop)
		}
	}
	bad := []struct{ link, reason string }{
		{"hy2://pw@h.example.com:,#x", "invalid port"},
		{"hy2://pw@h.example.com:-#x", "invalid port"},
		{"hy2://pw@h.example.com:,,-,#x", "invalid port"},
		{"hy2://pw@h.example.com:30000-20000#x", "invalid port"},
		{"hy2://pw@h.example.com:443?mport=abc#x", "invalid port range"},
		{"hy2://pw@h.example.com:443?obfs=salamander#x", "salamander"},
	}
	for _, c := range bad {
		if _, err := ParseLink(c.link); err == nil || !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s: err = %v, want one about %q", c.link, err, c.reason)
		}
	}
}

func TestBadHysteria2LineDoesNotFailTheRest(t *testing.T) {
	res, err := Parse([]byte("trojan://pw@b.example.com:443#B\nhy2://pw@h.example.com:,#x\nhy2://pw@h.example.com:-#y"))
	if err != nil || len(res.Nodes) != 1 || len(res.Skipped) != 2 {
		t.Fatalf("nodes %d skipped %v err %v", len(res.Nodes), res.Skipped, err)
	}
}

func TestSafelyRecoversAPanic(t *testing.T) {
	_, err := safely(func() (node.Node, error) { panic("index out of range") })
	if !errors.Is(err, errParserFailed) {
		t.Fatalf("err = %v", err)
	}
}
