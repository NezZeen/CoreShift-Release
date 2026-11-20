package core

import (
	"encoding/json"
	"testing"

	"go.yaml.in/yaml/v3"

	"coreshift/engine/internal/node"
)

// The VMess security each core asks for: aes-128-gcm where Xray's servers
// refuse what the core sends for the link's value (TestProtocolMatrixLoopback
// shows it live), the link's value elsewhere.
func TestVMessSecurityXrayServersTake(t *testing.T) {
	for _, c := range []struct {
		cipher          string
		singBox, mihomo string
	}{
		{"", "aes-128-gcm", "auto"},
		{"auto", "aes-128-gcm", "auto"},
		{"AUTO", "aes-128-gcm", "auto"},
		{"none", "aes-128-gcm", "aes-128-gcm"},
		{"zero", "aes-128-gcm", "aes-128-gcm"},
		{"aes-128-gcm", "aes-128-gcm", "aes-128-gcm"},
		{"chacha20-poly1305", "chacha20-poly1305", "chacha20-poly1305"},
	} {
		n := node.Node{Name: "v", Protocol: node.VMess, Server: "example.com", Port: 443, UUID: "5f0d7c0e-3b7a-4a59-9a59-6d4f3c1b2a10", Cipher: c.cipher}
		b, err := singBox{}.Render(&n, Options{})
		if err != nil {
			t.Fatal(err)
		}
		var sb struct {
			Outbounds []map[string]any `json:"outbounds"`
		}
		if err := json.Unmarshal(b, &sb); err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, o := range sb.Outbounds {
			if o["type"] == "vmess" {
				got, _ = o["security"].(string)
			}
		}
		if got != c.singBox {
			t.Errorf("sing-box, %q: security %q, want %q", c.cipher, got, c.singBox)
		}
		b, err = mihomo{}.Render(&n, Options{})
		if err != nil {
			t.Fatal(err)
		}
		var mh struct {
			Proxies []map[string]any `yaml:"proxies"`
		}
		if err := yaml.Unmarshal(b, &mh); err != nil {
			t.Fatal(err)
		}
		got = ""
		for _, p := range mh.Proxies {
			if p["type"] == "vmess" {
				got, _ = p["cipher"].(string)
			}
		}
		if got != c.mihomo {
			t.Errorf("mihomo, %q: cipher %q, want %q", c.cipher, got, c.mihomo)
		}
	}
}
