package core

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"coreshift/engine/internal/node"
)

// TestProtocolMatrixLoopback runs a real server for each protocol and
// transport CoreShift reads from subscriptions (sing-box for most, Xray for
// XHTTP, which sing-box cannot serve) on 127.0.0.1, and every core that
// CoreShift says can run the node as its client: a download must get
// through. A core Compatible lets connect and that then cannot is the bug
// this looks for: the user sees "no connection" on a server that works. A
// new core version that changed its config is found here first. Needs
// XRAY_BIN and SINGBOX_BIN (the servers), and MIHOMO_BIN for mihomo as a
// client; Hysteria2 has its own test (TestHysteria2Loopback).
func TestProtocolMatrixLoopback(t *testing.T) {
	bins := map[Kind]string{Xray: os.Getenv("XRAY_BIN"), SingBox: os.Getenv("SINGBOX_BIN"), Mihomo: os.Getenv("MIHOMO_BIN")}
	if bins[SingBox] == "" || bins[Xray] == "" {
		t.Skip("SINGBOX_BIN and XRAY_BIN run the servers")
	}
	const (
		uuid  = "5f0d7c0e-3b7a-4a59-9a59-6d4f3c1b2a10"
		pass  = "matrix-secret"
		sni   = "loop.test"
		rsni  = "reality.test"
		short = "0123abcd"
	)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 128<<10))
	}))
	defer web.Close()
	// What REALITY borrows a handshake from: any TLS 1.3 server.
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	target.EnableHTTP2 = true
	target.StartTLS()
	defer target.Close()
	targetPort := target.Listener.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	certFile, keyFile, pin := selfSignedCert(t, dir, sni)
	priv, pub := realityKeys(t)
	ss2022 := base64.StdEncoding.EncodeToString(make([]byte, 16))

	type tcase struct {
		name string
		n    node.Node
	}
	var cases []tcase
	// server names the implementation the cases added next run against.
	server := "sing-box"
	add := func(name string, n node.Node) {
		name = server + " server: " + name
		n.Name, n.Server = name, "127.0.0.1"
		cases = append(cases, tcase{name, n})
	}
	tlsOn := func(alpn ...string) *node.TLS { return &node.TLS{ServerName: sni, PinSHA256: pin, ALPN: alpn} }

	// The sing-box server: one inbound a case.
	sbTLS := func(alpn ...string) obj {
		o := obj{"enabled": true, "server_name": sni, "certificate_path": certFile, "key_path": keyFile}
		if len(alpn) > 0 {
			o["alpn"] = alpn
		}
		return o
	}
	var inbounds []any
	in := func(o obj) uint16 {
		p := freePort(t).Port()
		o["listen"], o["listen_port"] = "127.0.0.1", p
		inbounds = append(inbounds, o)
		return p
	}
	vlessUser := []any{obj{"uuid": uuid}}

	p := in(obj{"type": "vless", "users": vlessUser, "tls": sbTLS()})
	add("vless/tcp/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn()})

	p = in(obj{"type": "vless", "users": vlessUser, "tls": sbTLS(), "transport": obj{"type": "ws", "path": "/ws"}})
	add("vless/ws/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn(), Transport: node.Transport{Network: node.NetWS, Path: "/ws", Host: sni}})

	p = in(obj{"type": "vless", "users": vlessUser, "tls": sbTLS("h2"), "transport": obj{"type": "grpc", "service_name": "svc"}})
	add("vless/grpc/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn("h2"), Transport: node.Transport{Network: node.NetGRPC, ServiceName: "svc"}})

	p = in(obj{"type": "vless", "users": vlessUser, "tls": sbTLS(), "transport": obj{"type": "httpupgrade", "path": "/up"}})
	add("vless/httpupgrade/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn(), Transport: node.Transport{Network: node.NetHTTPUpgrade, Path: "/up", Host: sni}})

	p = in(obj{"type": "vless", "users": []any{obj{"uuid": uuid, "flow": "xtls-rprx-vision"}}, "tls": obj{
		"enabled": true, "server_name": rsni,
		"reality": obj{"enabled": true, "handshake": obj{"server": "127.0.0.1", "server_port": targetPort},
			"private_key": priv, "short_id": []string{short}},
	}})
	add("vless/reality/vision", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, Flow: "xtls-rprx-vision",
		TLS: &node.TLS{ServerName: rsni, Fingerprint: "chrome", Reality: &node.Reality{PublicKey: pub, ShortID: short}}})

	p = in(obj{"type": "vmess", "users": []any{obj{"uuid": uuid, "alterId": 0}}, "tls": sbTLS(), "transport": obj{"type": "ws", "path": "/vm"}})
	add("vmess/ws/tls", node.Node{Protocol: node.VMess, Port: p, UUID: uuid, Cipher: "auto", TLS: tlsOn(), Transport: node.Transport{Network: node.NetWS, Path: "/vm", Host: sni}})

	p = in(obj{"type": "vmess", "users": []any{obj{"uuid": uuid, "alterId": 0}}})
	add("vmess/tcp", node.Node{Protocol: node.VMess, Port: p, UUID: uuid, Cipher: "auto"})

	p = in(obj{"type": "trojan", "users": []any{obj{"password": pass}}, "tls": sbTLS()})
	add("trojan/tcp/tls", node.Node{Protocol: node.Trojan, Port: p, Password: pass, TLS: tlsOn()})

	p = in(obj{"type": "trojan", "users": []any{obj{"password": pass}}, "tls": sbTLS("h2"), "transport": obj{"type": "grpc", "service_name": "tg"}})
	add("trojan/grpc/tls", node.Node{Protocol: node.Trojan, Port: p, Password: pass, TLS: tlsOn("h2"), Transport: node.Transport{Network: node.NetGRPC, ServiceName: "tg"}})

	for _, m := range []string{"aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305"} {
		p = in(obj{"type": "shadowsocks", "method": m, "password": pass})
		add("shadowsocks/"+m, node.Node{Protocol: node.Shadowsocks, Port: p, Cipher: m, Password: pass})
	}
	p = in(obj{"type": "shadowsocks", "method": "2022-blake3-aes-128-gcm", "password": ss2022})
	add("shadowsocks/2022-blake3-aes-128-gcm", node.Node{Protocol: node.Shadowsocks, Port: p, Cipher: "2022-blake3-aes-128-gcm", Password: ss2022})

	p = freeUDPPort(t)
	inbounds = append(inbounds, obj{"type": "tuic", "listen": "127.0.0.1", "listen_port": p, "users": []any{obj{"uuid": uuid, "password": pass}},
		"congestion_control": "bbr", "tls": sbTLS("h3")})
	add("tuic/v5", node.Node{Protocol: node.TUIC, Port: p, UUID: uuid, Password: pass, TLS: tlsOn("h3"), TUIC: &node.TUICOptions{CongestionControl: "bbr"}})

	p = in(obj{"type": "anytls", "users": []any{obj{"password": pass}}, "tls": sbTLS()})
	add("anytls", node.Node{Protocol: node.AnyTLS, Port: p, Password: pass, TLS: tlsOn()})

	startServer(t, bins[SingBox], dir, "sing-box-server.json", obj{
		"log":       obj{"level": "warn"},
		"inbounds":  inbounds,
		"outbounds": []any{obj{"type": "direct"}},
	}, func(path string) []string { return []string{"run", "-c", path, "-D", dir} })

	// The Xray server, as most panels run (Remnawave, 3x-ui, Marzban): the
	// same protocols, and XHTTP, which sing-box cannot serve.
	server = "xray"
	xTLS := func(alpn ...string) obj {
		o := obj{"certificates": []any{obj{"certificateFile": certFile, "keyFile": keyFile}}}
		if len(alpn) > 0 {
			o["alpn"] = alpn
		}
		return o
	}
	var xin []any
	xinb := func(proto string, settings, stream obj) uint16 {
		p := freePort(t).Port()
		o := obj{"listen": "127.0.0.1", "port": p, "protocol": proto, "settings": settings}
		if stream != nil {
			o["streamSettings"] = stream
		}
		xin = append(xin, o)
		return p
	}
	vlessIn := obj{"clients": []any{obj{"id": uuid}}, "decryption": "none"}
	realityIn := func(network string, extra obj) obj {
		o := obj{"network": network, "security": "reality",
			"realitySettings": obj{"target": target.Listener.Addr().String(), "serverNames": []string{rsni}, "privateKey": priv, "shortIds": []string{short}}}
		for k, v := range extra {
			o[k] = v
		}
		return o
	}
	realityNode := func() *node.TLS {
		return &node.TLS{ServerName: rsni, Fingerprint: "chrome", Reality: &node.Reality{PublicKey: pub, ShortID: short}}
	}

	p = xinb("vless", vlessIn, obj{"network": "raw", "security": "tls", "tlsSettings": xTLS()})
	add("vless/tcp/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn()})
	p = xinb("vless", vlessIn, obj{"network": "ws", "wsSettings": obj{"path": "/ws"}, "security": "tls", "tlsSettings": xTLS()})
	add("vless/ws/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn(), Transport: node.Transport{Network: node.NetWS, Path: "/ws", Host: sni}})
	p = xinb("vless", vlessIn, obj{"network": "grpc", "grpcSettings": obj{"serviceName": "svc"}, "security": "tls", "tlsSettings": xTLS("h2")})
	add("vless/grpc/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn("h2"), Transport: node.Transport{Network: node.NetGRPC, ServiceName: "svc"}})
	p = xinb("vless", vlessIn, obj{"network": "httpupgrade", "httpupgradeSettings": obj{"path": "/up"}, "security": "tls", "tlsSettings": xTLS()})
	add("vless/httpupgrade/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn(), Transport: node.Transport{Network: node.NetHTTPUpgrade, Path: "/up", Host: sni}})
	p = xinb("vless", obj{"clients": []any{obj{"id": uuid, "flow": "xtls-rprx-vision"}}, "decryption": "none"}, realityIn("raw", nil))
	add("vless/reality/vision", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, Flow: "xtls-rprx-vision", TLS: realityNode()})
	p = xinb("vless", vlessIn, realityIn("grpc", obj{"grpcSettings": obj{"serviceName": "rg"}}))
	add("vless/reality/grpc", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: realityNode(), Transport: node.Transport{Network: node.NetGRPC, ServiceName: "rg"}})
	p = xinb("vless", vlessIn, obj{"network": "xhttp", "xhttpSettings": obj{"path": "/xh"}, "security": "tls", "tlsSettings": xTLS("h2", "http/1.1")})
	add("vless/xhttp/tls", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: tlsOn("h2"), Transport: node.Transport{Network: node.NetXHTTP, Path: "/xh", Host: sni}})
	p = xinb("vless", vlessIn, realityIn("xhttp", obj{"xhttpSettings": obj{"path": "/xr"}}))
	add("vless/xhttp/reality", node.Node{Protocol: node.VLESS, Port: p, UUID: uuid, TLS: realityNode(), Transport: node.Transport{Network: node.NetXHTTP, Path: "/xr"}})
	p = xinb("vmess", obj{"clients": []any{obj{"id": uuid}}}, obj{"network": "ws", "wsSettings": obj{"path": "/vm"}, "security": "tls", "tlsSettings": xTLS()})
	add("vmess/ws/tls", node.Node{Protocol: node.VMess, Port: p, UUID: uuid, Cipher: "auto", TLS: tlsOn(), Transport: node.Transport{Network: node.NetWS, Path: "/vm", Host: sni}})
	// "scy=none" of a vmess:// link: the client's choice; Xray's servers
	// refuse what sing-box and mihomo send for it (vmessSecurity).
	p = xinb("vmess", obj{"clients": []any{obj{"id": uuid}}}, obj{"network": "ws", "wsSettings": obj{"path": "/vn"}, "security": "tls", "tlsSettings": xTLS()})
	add("vmess/ws/tls/none", node.Node{Protocol: node.VMess, Port: p, UUID: uuid, Cipher: "none", TLS: tlsOn(), Transport: node.Transport{Network: node.NetWS, Path: "/vn", Host: sni}})
	p = xinb("trojan", obj{"clients": []any{obj{"password": pass}}}, obj{"network": "raw", "security": "tls", "tlsSettings": xTLS()})
	add("trojan/tcp/tls", node.Node{Protocol: node.Trojan, Port: p, Password: pass, TLS: tlsOn()})
	p = xinb("shadowsocks", obj{"method": "2022-blake3-aes-128-gcm", "password": ss2022, "network": "tcp,udp"}, nil)
	add("shadowsocks/2022-blake3-aes-128-gcm", node.Node{Protocol: node.Shadowsocks, Port: p, Cipher: "2022-blake3-aes-128-gcm", Password: ss2022})
	p = xinb("shadowsocks", obj{"method": "aes-128-gcm", "password": pass, "network": "tcp,udp"}, nil)
	add("shadowsocks/aes-128-gcm", node.Node{Protocol: node.Shadowsocks, Port: p, Cipher: "aes-128-gcm", Password: pass})

	startServer(t, bins[Xray], dir, "xray-server.json", obj{
		"log":      obj{"loglevel": "warning"},
		"inbounds": xin,
		// Xray 26.11 blocks private addresses after a server's inbound
		// unless told; the test's target is on 127.0.0.1.
		"outbounds": []any{obj{"protocol": "freedom", "settings": obj{
			"finalRules": []any{obj{"action": "allow", "ip": []string{"127.0.0.1/32"}}},
		}}},
	}, func(path string) []string { return []string{"run", "-c", path} })

	// Pairs of implementations that do not talk, whatever CoreShift writes:
	// sing-box's HTTPUpgrade server refuses Xray's client, whose request
	// looks like a real WebSocket one ("real websocket request received").
	// The chain goes on to the next core there.
	//
	// Xray servers from 26.9.8 take a REALITY handshake only with an
	// X25519MLKEM768 key share, which sing-box (1.14) and mihomo (1.19) do
	// not send: on such a server REALITY works with Xray alone
	// (SagerNet/sing-box#4520, XTLS/Xray-core#6477).
	known := map[string][]Kind{
		"sing-box server: vless/httpupgrade/tls": {Xray},
		"xray server: vless/reality/vision":      {SingBox, Mihomo},
		"xray server: vless/reality/grpc":        {SingBox, Mihomo},
	}

	var mu sync.Mutex
	table := map[string]map[Kind]string{}
	note := func(c string, k Kind, v string) {
		mu.Lock()
		defer mu.Unlock()
		if table[c] == nil {
			table[c] = map[Kind]string{}
		}
		table[c][k] = v
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, a := range Adapters() {
				n := c.n
				if n.TLS != nil {
					tls := *n.TLS
					n.TLS = &tls
				}
				if err := a.Supports(&n); err != nil {
					// A core that cannot pin takes the certificate unchecked.
					if n.TLS != nil && n.TLS.PinSHA256 != "" {
						n.TLS.PinSHA256, n.TLS.Insecure = "", true
					}
					if a.Supports(&n) != nil {
						note(c.name, a.Kind(), "-")
						continue
					}
				}
				if bins[a.Kind()] == "" {
					note(c.name, a.Kind(), "?")
					continue
				}
				t.Run(string(a.Kind()), func(t *testing.T) {
					if err := fetchThrough(t, a, bins[a.Kind()], n, web.URL, 8*time.Second); err != nil {
						if slices.Contains(known[c.name], a.Kind()) {
							note(c.name, a.Kind(), "known")
							t.Skipf("known: %v", err)
						}
						note(c.name, a.Kind(), "FAIL")
						t.Errorf("%s through %s: %v", c.name, a.Kind(), err)
						return
					}
					note(c.name, a.Kind(), "ok")
				})
			}
		})
	}
	names := make([]string, 0, len(table))
	for k := range table {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, k := range names {
		b.WriteString(k)
		for _, a := range Adapters() {
			b.WriteString("\t" + string(a.Kind()) + "=" + table[k][a.Kind()])
		}
		b.WriteString("\n")
	}
	t.Logf("matrix (- CoreShift does not run it with that core; known: see known):\n%s", b.String())
}

// realityKeys is a REALITY key pair as panels write it: X25519, base64url
// without padding.
func realityKeys(t *testing.T) (private, public string) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	return enc.EncodeToString(k.Bytes()), enc.EncodeToString(k.PublicKey().Bytes())
}
