package subscription

import "testing"

// No input may make the parsers panic: a subscription body comes from the
// network and Parse runs on the service's background updater. Parse and
// ParseLink recover a panic themselves; here it is passed on for the fuzzer
// to report. Run with: go test ./internal/subscription -fuzz FuzzParseLink
func FuzzParseLink(f *testing.F) {
	for _, s := range []string{
		"vless://" + uuid1 + "@example.com:443?security=reality&pbk=K&type=ws&path=%2Fws%3Fed%3D2048#n",
		"ss://YWVzLTI1Ni1nY206c2VjcmV0@[::1]:8388/?plugin=obfs-local%3Bobfs%3Dhttp#n",
		"ss://YWVzLTEyOC1nY206c2VjcmV0QGV4YW1wbGUuY29tOjgzODg=#Legacy",
		"hy2://pw@h.example.com:,#x", "hy2://pw@h.example.com:-#x", "hy2://pw@h:443,20000-30000?mport=1-2#x",
		"tuic://a:b@h:1?alpn=h3", "wireguard://k@h:1?publickey=p&address=10.0.0.1&reserved=AQID",
		"vmess://eyJhZGQiOiJhIiwicG9ydCI6MSwiaWQiOiJ4IiwibmV0Ijoid3MifQ==",
		"vless://u@h:1?type=xhttp&extra=%7B%22xmux%22%3A%7B%7D%7D",
		"http://user:pass@proxy:8080",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		rethrowPanics = true
		defer func() { rethrowPanics = false }()
		ParseLink(s)
	})
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"STATUS=x\nREMARKS=y\nvless://u@h:1#a\rtrojan://p@h:2#b",
		"proxies:\n  - {name: a, type: wireguard, server: a, port: 1, ip: 10.0.0.1, private-key: k, public-key: p, peers: [{public-key: x, reserved: [1,2]}]}\n",
		"proxies:\n  - {name: 0123, type: trojan, server: a, port: 1, password: 0123, ws-opts: {path: /a?ed=1}}\n",
		`{"outbounds":[{"type":"wireguard","peers":[{"address":"a","port":1,"reserved":[1,2,3]}],"address":["10.0.0.1/32"]}]}`,
		`[{"outbounds":[{"protocol":"hysteria","settings":{"address":"a","port":1},"streamSettings":{"finalmask":{"udp":[{"type":"salamander","settings":{"password":"x"}}],"quicParams":{"brutalUp":"1g","udpHop":{"ports":"1-2"}}}}}]}]`,
		`["vless://u@h:1#a"]`, "[Proxy]\nx = ss, a, 1", "# a\n// b",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		rethrowPanics = true
		defer func() { rethrowPanics = false }()
		Parse(b)
	})
}
