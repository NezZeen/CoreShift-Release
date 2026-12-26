package subscription

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"coreshift/engine/internal/node"
)

// Xray JSON subscriptions are what panels such as Remnawave serve to
// Xray-based apps: one config, or a list of them, each a complete Xray
// config whose proxy outbounds are the servers. The rest of the config (the
// inbounds, routing, balancers, observatory) is for the app that runs it;
// CoreShift keeps the servers, in the order the config lists them, and picks
// among them itself.

// xrayNotServers are outbound protocols that carry traffic nowhere remote.
var xrayNotServers = map[string]bool{
	"freedom": true, "direct": true, "blackhole": true, "block": true, "dns": true, "loopback": true,
}

// parseXrayJSON reads a list of Xray configs, or the one config.
func parseXrayJSON(configs []fields) (Result, error) {
	res := Result{Format: FormatXray}
	idx := 0
	template := false
	// byTag marks the nodes named after their outbound's tag ("proxy-2"),
	// as the servers of a config that holds several are: Remnawave lists
	// its automatic selection ("🎲 Автовыбор") as such a config, next to a
	// config per server named by its "remarks".
	var byTag []bool
	for _, cfg := range configs {
		if _, ok := cfg["remnawave"]; ok {
			template = true
		}
		var proxies []fields
		for _, o := range cfg.list("outbounds") {
			if !xrayNotServers[strings.ToLower(o.str("protocol"))] {
				proxies = append(proxies, o)
			}
		}
		selectors := xrayBalancerSelectors(cfg)
		for _, o := range proxies {
			idx++
			n, err := safely(func() (node.Node, error) { return xrayOutbound(o, cfg.str("remarks", "remark"), len(proxies) == 1) })
			if err != nil {
				res.skip(Skipped{Index: idx, Kind: skipKind(o.str("protocol")), Reason: err.Error()})
				continue
			}
			if n.Protocol == node.Hysteria2 {
				// The fields hold what sing-box and mihomo need; Xray gets
				// the panel's own outbound, finalmask and all.
				if raw, err := nativeXray(o); err == nil {
					n.Native = map[string]json.RawMessage{"xray": raw}
				}
			}
			res.Nodes = append(res.Nodes, n)
			byTag = append(byTag, len(proxies) > 1 && strings.TrimSpace(o.str("remarks", "name")) == "")
			if inBalancer(o.str("tag"), selectors) {
				res.Auto = append(res.Auto, n.Fingerprint())
			}
		}
	}
	res.Nodes = dropTagTwins(res.Nodes, byTag)
	res.Routing = xrayRouting(configs)
	if len(res.Nodes) == 0 && res.SkippedTotal == 0 && template {
		return res, errors.New("this is a Remnawave template, not a subscription: the panel adds the servers when it serves it to an app")
	}
	return res, nil
}

// nativeXray is a panel's proxy outbound as CoreShift's Xray config can
// carry it: under the tag the config's routing leads to, and without links
// to the panel's other outbounds (a dialer proxy or proxySettings), which
// that config does not have.
func nativeXray(o fields) (json.RawMessage, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	var c map[string]any
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	c["tag"] = "proxy"
	delete(c, "proxySettings")
	if ss, ok := c["streamSettings"].(map[string]any); ok {
		if so, ok := ss["sockopt"].(map[string]any); ok {
			delete(so, "dialerProxy")
			if len(so) == 0 {
				delete(ss, "sockopt")
			}
		}
	}
	return json.Marshal(c)
}

// dropTagTwins leaves out the nodes named by their tag (byTag) that are
// also in the list under a name of their own: the same server, with the
// same fingerprint, so the automatic selection (Result.Auto) still finds
// it. Without twins nothing is dropped, tag names or not.
func dropTagTwins(nodes []node.Node, byTag []bool) []node.Node {
	named := map[string]bool{}
	for i := range nodes {
		if !byTag[i] {
			named[nodes[i].Fingerprint()] = true
		}
	}
	out := nodes[:0:0]
	for i := range nodes {
		if !byTag[i] || !named[nodes[i].Fingerprint()] {
			out = append(out, nodes[i])
		}
	}
	return out
}

// xrayBalancerSelectors returns what the config's balancers select from:
// outbound tags, of which Xray takes every outbound whose tag starts with one.
func xrayBalancerSelectors(cfg fields) []string {
	var out []string
	for _, b := range cfg.sub("routing").list("balancers") {
		for _, sel := range b.strs("selector") {
			if sel != "" {
				out = append(out, sel)
			}
		}
	}
	return out
}

func inBalancer(tag string, selectors []string) bool {
	for _, sel := range selectors {
		if strings.HasPrefix(tag, sel) {
			return true
		}
	}
	return false
}

// xrayOutbound converts one proxy outbound. remarks is the config's own
// name, used when the outbound's tag is the generic "proxy" and the config
// holds one server only.
func xrayOutbound(o fields, remarks string, only bool) (node.Node, error) {
	proto := strings.ToLower(o.str("protocol"))
	settings := o.sub("settings")
	n := node.Node{Name: strings.TrimSpace(o.str("remarks", "name"))}
	if n.Name == "" {
		tag := strings.TrimSpace(o.str("tag"))
		if (tag == "" || tag == "proxy") && only {
			tag = strings.TrimSpace(remarks)
		}
		n.Name = tag
	}
	var err error
	switch proto {
	case "vless", "vmess":
		n.Protocol = node.Protocol(proto)
		// A server with its users, or, in the newer flat form, both in settings.
		srv, user := settings, settings
		if vnext := settings.list("vnext"); len(vnext) > 0 {
			srv = vnext[0]
			user = fields{}
			if users := srv.list("users"); len(users) > 0 {
				user = users[0]
			}
		}
		n.Server = strings.TrimSpace(srv.str("address"))
		if n.Port, err = parsePort(srv.str("port")); err != nil {
			return n, err
		}
		n.UUID = user.str("id")
		if proto == "vless" {
			n.Flow = user.str("flow")
			if e := user.str("encryption"); e != "none" {
				n.Encryption = e
			}
		} else {
			n.AlterID = user.int("alterId")
			if n.Cipher = user.str("security"); n.Cipher == "" {
				n.Cipher = "auto"
			}
		}
	case "trojan", "shadowsocks", "ss":
		srv := settings
		if servers := settings.list("servers"); len(servers) > 0 {
			srv = servers[0]
		}
		n.Server = strings.TrimSpace(srv.str("address"))
		if n.Port, err = parsePort(srv.str("port")); err != nil {
			return n, err
		}
		n.Password = srv.str("password")
		if proto == "trojan" {
			n.Protocol = node.Trojan
		} else {
			n.Protocol = node.Shadowsocks
			n.Cipher = srv.str("method")
		}
	case "wireguard":
		return xrayWireGuard(n, settings)
	case "hysteria":
		return xrayHysteria(n, settings, o.sub("streamSettings"))
	default:
		return n, fmt.Errorf("unsupported protocol %q", proto)
	}
	ss := o.sub("streamSettings")
	if n.Transport, err = xrayTransport(ss); err != nil {
		return n, err
	}
	if n.TLS, err = xrayTLS(ss); err != nil {
		return n, err
	}
	return n, finish(&n)
}

func xrayWireGuard(n node.Node, s fields) (node.Node, error) {
	n.Protocol = node.WireGuard
	wg := &node.WireGuardOptions{PrivateKey: s.str("secretKey"), MTU: s.int("mtu")}
	peers := s.list("peers")
	if len(peers) == 0 {
		return n, errors.New("wireguard: no peer")
	}
	peer := peers[0]
	host, port, ok := splitEndpoint(peer.str("endpoint"))
	if !ok {
		return n, errors.New("wireguard: the peer has no endpoint")
	}
	n.Server = host
	var err error
	if n.Port, err = parsePort(port); err != nil {
		return n, err
	}
	wg.PeerPublicKey = peer.str("publicKey")
	wg.PreSharedKey = peer.str("preSharedKey")
	if wg.Address, err = parsePrefixes(s.strs("address")); err != nil {
		return n, err
	}
	for _, r := range s.strs("reserved") {
		var b uint8
		if _, err := fmt.Sscan(r, &b); err != nil {
			return n, errors.New("wireguard: invalid reserved bytes")
		}
		wg.Reserved = append(wg.Reserved, b)
	}
	n.WireGuard = wg
	return n, finish(&n)
}

// xrayHysteria reads Xray's Hysteria2 client, as Xray 26 and Remnawave
// (2.7+) write it:
//
//	"protocol": "hysteria", "settings": {"version": 2, "address": …, "port": …},
//	"streamSettings": {"network": "hysteria", "security": "tls",
//	  "hysteriaSettings": {"version": 2, "auth": …},
//	  "tlsSettings": {"serverName", "alpn", "pinnedPeerCertSha256", …},
//	  "finalmask": {"udp": [{"type": "salamander", "settings": {"password": …}}],
//	    "quicParams": {"congestion", "brutalUp", "brutalDown", "udpHop": {"ports", "interval"}}}}
//
// Only these options are read; Xray itself runs the outbound as the panel
// wrote it (nativeXray). Port hopping comes as quicParams.udpHop or as a
// "udphop" UDP mask (Remnawave 3.4+). A UDP mask other than Salamander and
// udphop, which the server would expect and no other client speaks, makes
// the server unusable.
func xrayHysteria(n node.Node, settings, ss fields) (node.Node, error) {
	n.Protocol = node.Hysteria2
	hs := ss.sub("hysteriaSettings")
	for _, v := range []string{settings.str("version"), hs.str("version")} {
		if v != "" && v != "2" {
			return n, fmt.Errorf("hysteria version %s is not supported, only 2", v)
		}
	}
	if network := strings.ToLower(ss.str("network")); network != "hysteria" && network != "" {
		return n, fmt.Errorf("hysteria over transport %q is not supported", network)
	}
	n.Server = strings.TrimSpace(settings.str("address"))
	var err error
	if n.Port, err = parsePort(settings.str("port")); err != nil {
		return n, err
	}
	n.Password = hs.str("auth")
	switch security := strings.ToLower(ss.str("security")); security {
	case "tls":
		if n.TLS, err = xrayTLS(ss); err != nil {
			return n, err
		}
	case "", "none":
		// Hysteria is QUIC, always TLS: without settings the defaults apply.
		n.TLS = &node.TLS{}
	default:
		return n, fmt.Errorf("hysteria with security %q is not supported", security)
	}
	n.TLS.Fingerprint = "" // uTLS has no QUIC form; the cores ignore it
	if pin := ss.sub("tlsSettings").str("pinnedPeerCertSha256"); pin != "" {
		if n.TLS.PinSHA256, err = node.NormalizePin(pin); err != nil {
			return n, err
		}
	}
	opts, err := xrayFinalMask(ss.sub("finalmask"))
	if err != nil {
		return n, err
	}
	if opts != (node.Hysteria2Options{}) {
		n.Hysteria2 = &opts
	}
	return n, finish(&n)
}

// xrayFinalMask reads what of Xray's finalmask a Hysteria2 client needs:
// Salamander obfuscation, the bandwidth for Brutal and port hopping. The
// rest of quicParams (windows, timeouts) tunes the client alone, and TCP
// masks do not apply to QUIC.
func xrayFinalMask(fm fields) (node.Hysteria2Options, error) {
	var o node.Hysteria2Options
	for _, m := range fm.list("udp") {
		switch typ := strings.ToLower(m.str("type")); typ {
		case "salamander":
			if o.Obfs != "" {
				return o, errors.New("hysteria: more than one salamander mask")
			}
			o.Obfs, o.ObfsPassword = "salamander", m.sub("settings").str("password")
			if o.ObfsPassword == "" {
				return o, errors.New("hysteria: salamander without a password")
			}
		case "udphop":
			// Port hopping as a UDP mask (Xray 26.x, Remnawave): the ports
			// to hop over; quicParams.udpHop, when also there, says the same.
			ports := m.sub("settings").str("remotePorts", "ports")
			if ports == "" {
				return o, errors.New("hysteria: udphop without ports")
			}
			p, err := node.NormalizePorts(ports)
			if err != nil {
				return o, fmt.Errorf("hysteria: port hopping: %w", err)
			}
			o.Ports = p
		default:
			return o, fmt.Errorf("hysteria: UDP mask %q is not supported", typ)
		}
	}
	qp := fm.sub("quicParams")
	switch congestion := strings.ToLower(qp.str("congestion")); congestion {
	case "", "brutal", "force-brutal":
		// Brutal at the given rates; without them the cores fall back to BBR.
		var err error
		if o.UpMbps, err = xrayMbps(qp.str("brutalUp")); err != nil {
			return o, err
		}
		if o.DownMbps, err = xrayMbps(qp.str("brutalDown")); err != nil {
			return o, err
		}
	case "bbr", "reno":
		// sing-box and mihomo pick BBR when given no rates.
	default:
		return o, fmt.Errorf("hysteria: unknown congestion control %q", congestion)
	}
	if ports := qp.sub("udpHop").str("ports"); ports != "" {
		var err error
		if o.Ports, err = node.NormalizePorts(ports); err != nil {
			return o, fmt.Errorf("hysteria: port hopping: %w", err)
		}
	}
	return o, nil
}

// xrayMbps converts an Xray bandwidth ("100 mbps", "1g", "500kbps"; a bare
// number is bits per second) to whole Mbps, the unit of the other cores.
// Xray counts a megabit as 1024 kilobits, so "100 mbps" stays 100.
func xrayMbps(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, nil
	}
	end := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if end < 0 {
		end = len(s)
	}
	v, err := strconv.ParseFloat(s[:end], 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("hysteria: invalid bandwidth %q", s)
	}
	switch unit := strings.TrimSpace(s[end:]); unit {
	case "", "b", "bps":
		v /= 1 << 20
	case "k", "kb", "kbps":
		v /= 1 << 10
	case "m", "mb", "mbps":
	case "g", "gb", "gbps":
		v *= 1 << 10
	case "t", "tb", "tbps":
		v *= 1 << 20
	default:
		return 0, fmt.Errorf("hysteria: invalid bandwidth %q", s)
	}
	if v > 1<<20 {
		return 0, fmt.Errorf("hysteria: bandwidth %q is out of range", s)
	}
	return int(math.Round(v)), nil
}

// splitEndpoint splits "host:port" and "[v6]:port".
func splitEndpoint(s string) (host, port string, ok bool) {
	i := strings.LastIndex(s, ":")
	if i <= 0 {
		return "", "", false
	}
	return strings.Trim(s[:i], "[]"), s[i+1:], true
}

// xrayTransport reads streamSettings' network and its settings.
func xrayTransport(ss fields) (node.Transport, error) {
	switch network := strings.ToLower(ss.str("network")); network {
	case "", "tcp", "raw":
		t := node.Transport{Network: node.NetTCP}
		tcp := ss.sub("tcpSettings")
		if len(tcp) == 0 {
			tcp = ss.sub("rawSettings")
		}
		h := tcp.sub("header")
		if h.str("type") == "http" {
			t.HeaderType = "http"
			req := h.sub("request")
			if paths := req.strs("path"); len(paths) > 0 {
				t.Path = paths[0]
			}
			if hosts := req.sub("headers").strs("Host"); len(hosts) > 0 {
				t.Host = hosts[0]
			}
		}
		return t, nil
	case "ws", "websocket":
		w := ss.sub("wsSettings")
		t := node.Transport{Network: node.NetWS, Host: w.str("host")}
		if t.Host == "" {
			t.Host = w.sub("headers").str("Host", "host")
		}
		t.Path, t.EarlyData = splitEarlyData(w.str("path"))
		return t, nil
	case "grpc":
		g := ss.sub("grpcSettings")
		t := node.Transport{Network: node.NetGRPC, ServiceName: g.str("serviceName"), Host: g.str("authority")}
		if g.bool("multiMode") {
			t.Mode = "multi"
		}
		return t, nil
	case "http", "h2":
		h := ss.sub("httpSettings")
		t := node.Transport{Network: node.NetHTTP, Path: h.str("path")}
		if hosts := h.strs("host"); len(hosts) > 0 {
			t.Host = hosts[0]
		}
		return t, nil
	case "httpupgrade":
		h := ss.sub("httpupgradeSettings")
		return node.Transport{Network: node.NetHTTPUpgrade, Path: h.str("path"), Host: h.str("host")}, nil
	case "xhttp", "splithttp":
		x := ss.sub("xhttpSettings")
		if len(x) == 0 {
			x = ss.sub("splithttpSettings")
		}
		t := node.Transport{Network: node.NetXHTTP, Path: x.str("path"), Host: x.str("host"), Mode: x.str("mode")}
		if t.Mode == "auto" {
			t.Mode = ""
		}
		if extra, ok := x["extra"]; ok && extra != nil {
			b, err := json.Marshal(extra)
			if err != nil {
				return t, fmt.Errorf("xhttp: invalid extra: %w", err)
			}
			if t.Extra, err = node.SanitizeXHTTPExtra(string(b)); err != nil {
				return t, err
			}
		}
		return t, nil
	default:
		return node.Transport{}, fmt.Errorf("unsupported transport %q", network)
	}
}

// xrayTLS reads streamSettings' security: TLS, REALITY or none.
func xrayTLS(ss fields) (*node.TLS, error) {
	switch security := strings.ToLower(ss.str("security")); security {
	case "", "none":
		return nil, nil
	case "tls", "xtls":
		s := ss.sub("tlsSettings")
		return &node.TLS{
			ServerName:  s.str("serverName"),
			ALPN:        s.strs("alpn"),
			Insecure:    s.bool("allowInsecure"),
			Fingerprint: xrayFingerprint(s),
		}, nil
	case "reality":
		s := ss.sub("realitySettings")
		return &node.TLS{
			ServerName:  s.str("serverName"),
			Fingerprint: xrayFingerprint(s),
			Reality:     &node.Reality{PublicKey: s.str("publicKey"), ShortID: s.str("shortId"), SpiderX: s.str("spiderX")},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported security %q", security)
	}
}

func xrayFingerprint(s fields) string {
	if fp := s.str("fingerprint"); fp != "none" {
		return fp
	}
	return ""
}
