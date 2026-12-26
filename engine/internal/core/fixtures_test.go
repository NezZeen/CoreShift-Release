package core

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"testing"

	"coreshift/engine/internal/node"
	"coreshift/engine/internal/subscription"
)

const testUUID = "11111111-2222-3333-4444-555555555555"

// fixtures returns one node per protocol/transport combination worth
// rendering, parsed from share links so the whole pipeline is exercised.
// Keys are freshly generated and valid, because cores validate them.
func fixtures(t *testing.T) map[string]node.Node {
	t.Helper()
	x25519 := func() *ecdh.PrivateKey {
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	realityKey := base64.RawURLEncoding.EncodeToString(x25519().PublicKey().Bytes())
	wgPriv := x25519()
	wgPrivB64 := base64.StdEncoding.EncodeToString(wgPriv.Bytes())
	wgPeerB64 := base64.StdEncoding.EncodeToString(x25519().PublicKey().Bytes())
	ss2022Key := base64.StdEncoding.EncodeToString(make([]byte, 16))
	vmess := func(json string) string { return "vmess://" + base64.StdEncoding.EncodeToString([]byte(json)) }
	ssUser := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:secret"))

	links := map[string]string{
		"vless-reality-vision": "vless://" + testUUID + "@203.0.113.1:443?encryption=none&flow=xtls-rprx-vision" +
			"&security=reality&sni=www.example.com&fp=chrome&pbk=" + realityKey + "&sid=6ba85179e30d4fc2&type=tcp",
		"vless-xhttp-reality": "vless://" + testUUID + "@203.0.113.1:443?type=xhttp&path=%2Fxh&mode=packet-up" +
			"&security=reality&sni=www.example.com&pbk=" + realityKey + "&sid=ab",
		"vless-ws-tls-ed": "vless://" + testUUID + "@edge.example.com:443?type=ws&path=%2Fws%3Fed%3D2048" +
			"&host=edge.example.com&security=tls&sni=edge.example.com&alpn=http%2F1.1",
		"vless-grpc-tls":    "vless://" + testUUID + "@203.0.113.2:443?type=grpc&serviceName=svc&security=tls&sni=g.example.com",
		"vless-httpupgrade": "vless://" + testUUID + "@203.0.113.2:443?type=httpupgrade&path=%2Fup&host=u.example.com&security=tls",
		"vless-h2":          "vless://" + testUUID + "@203.0.113.2:443?type=http&path=%2Fh2&host=h.example.com&security=tls",
		"vmess-ws-tls": vmess(`{"v":"2","ps":"ws","add":"203.0.113.6","port":443,"id":"` + testUUID +
			`","aid":0,"scy":"auto","net":"ws","host":"v.example.com","path":"/vm","tls":"tls","sni":"v.example.com"}`),
		"vmess-tcp-http": vmess(`{"v":"2","ps":"http","add":"203.0.113.6","port":80,"id":"` + testUUID +
			`","aid":0,"net":"tcp","type":"http","host":"www.example.com","path":"/"}`),
		"vmess-alterid": vmess(`{"v":"2","ps":"legacy","add":"203.0.113.6","port":443,"id":"` + testUUID +
			`","aid":64,"net":"tcp","tls":"tls"}`),
		"trojan-tcp":  "trojan://pw@203.0.113.5:443?sni=t.example.com",
		"trojan-grpc": "trojan://pw@203.0.113.5:443?type=grpc&serviceName=svc&sni=t.example.com",
		"ss-aes":      "ss://" + ssUser + "@203.0.113.7:8388",
		"ss-2022":     "ss://2022-blake3-aes-128-gcm:" + url.PathEscape(ss2022Key) + "@203.0.113.8:443",
		"ss-obfs": "ss://" + ssUser + "@203.0.113.7:8388/?plugin=" +
			url.QueryEscape("obfs-local;obfs=http;obfs-host=example.com"),
		"ss-v2ray": "ss://" + ssUser + "@203.0.113.7:443/?plugin=" +
			url.QueryEscape("v2ray-plugin;mode=websocket;tls;host=example.com;path=/v"),
		"hy2": "hy2://auth@203.0.113.10:443,20000-30000/?sni=h.example.com&obfs=salamander&obfs-password=ob",
		"hy2-pin": "hy2://auth@203.0.113.10:443/?sni=h.example.com&pinSHA256=" +
			"21:14:0E:7C:D8:91:35:E9:7D:3F:9C:4B:89:A1:54:06:33:51:B2:77:E0:3F:D6:96:46:9F:DF:ED:12:FD:43:D0",
		"hy2-insecure":    "hy2://auth@203.0.113.10:443/?sni=h.example.com&insecure=1",
		"trojan-insecure": "trojan://pw@203.0.113.5:443?sni=t.example.com&allowInsecure=1",
		"tuic": "tuic://" + testUUID + ":pw@203.0.113.11:443?congestion_control=bbr&udp_relay_mode=native" +
			"&alpn=h3&sni=tu.example.com",
		"anytls": "anytls://pw@203.0.113.12:443?sni=a.example.com",
		"wireguard": "wg://" + url.PathEscape(wgPrivB64) + "@203.0.113.13:51820?publickey=" + url.QueryEscape(wgPeerB64) +
			"&address=10.7.0.2/32,fd00::2/128&reserved=1,2,3&mtu=1280",
	}
	out := map[string]node.Node{}
	for name, link := range links {
		n, err := subscription.ParseLink(link)
		if err != nil {
			t.Fatalf("fixture %s: %v", name, err)
		}
		n.Name = name
		out[name] = n
	}
	return out
}

// fixturesWithEdits is the fixtures and, besides them, servers carrying the user's
// own edit of their JSON, for the tests that have the cores check configs.
func fixturesWithEdits(t *testing.T) map[string]node.Node {
	t.Helper()
	out := fixtures(t)
	// The user's own edits of a server's JSON (part B of the JSON editor): the
	// generated outbound with a change of a field, for each core that takes
	// edits. The cores must accept the config that carries it.
	for _, base := range []string{"vless-reality-vision", "trojan-tcp", "vless-ws-tls-ed"} {
		n := out[base]
		n.Override = map[string]json.RawMessage{}
		for _, k := range []Kind{Xray, SingBox} {
			raw, err := Outbound(k, &n)
			if err != nil {
				t.Fatalf("fixture %s: %v", base, err)
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("fixture %s: %v", base, err)
			}
			if k == Xray {
				m["mux"] = map[string]any{"enabled": false}
			} else {
				m["tcp_fast_open"] = true
				m["server_port"] = 8443
			}
			edited, _ := json.Marshal(m)
			n.Override[string(k)] = edited
		}
		n.Name = base + "-edited"
		out[n.Name] = n
	}
	// A Hysteria2 server as a Remnawave Xray JSON subscription writes it
	// (node.Node.Native): Xray runs the panel's outbound, port hopping as a
	// "udphop" UDP mask and all.
	n := out["hy2"]
	n.Native = map[string]json.RawMessage{"xray": json.RawMessage(panelHysteria2)}
	n.Name = "hy2-panel"
	out[n.Name] = n
	return out
}

// panelHysteria2 is the outbound Remnawave 3.4 writes for a Hysteria2 host
// with Salamander and port hopping, on the hy2 fixture's address.
const panelHysteria2 = `{
  "tag": "proxy",
  "protocol": "hysteria",
  "settings": {"address": "203.0.113.10", "port": 443, "version": 2},
  "streamSettings": {
    "network": "hysteria",
    "hysteriaSettings": {"version": 2, "auth": "auth"},
    "security": "tls",
    "tlsSettings": {"serverName": "h.example.com", "alpn": ["h3"]},
    "finalmask": {
      "udp": [
        {"type": "salamander", "settings": {"password": "ob"}},
        {"type": "udphop", "settings": {"remotePorts": "20000-30000", "interval": "20-40", "mode": "intervalRemote"}}
      ],
      "quicParams": {"udpHop": {"ports": "20000-30000", "interval": 30}}
    }
  }
}`
