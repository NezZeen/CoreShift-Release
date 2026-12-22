// Package core renders a node.Node into the configuration of a specific proxy
// core (xray, sing-box, mihomo) and knows which nodes each core can run.
//
// Every core runs the same way: a Shadowsocks 2022 inbound on Options.Listen
// (see Key), which the gate in front of it forwards to, and a single
// outbound for the selected node. That is what makes cores interchangeable
// for auto-swap.
package core

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"coreshift/engine/internal/node"
)

type Kind string

const (
	Xray    Kind = "xray"
	SingBox Kind = "sing-box"
	Mihomo  Kind = "mihomo"
)

// Adapter describes one core.
type Adapter interface {
	Kind() Kind
	// Supports returns an *UnsupportedError if the core cannot run n.
	Supports(n *node.Node) error
	// Render builds the complete core configuration for n.
	Render(n *node.Node, o Options) ([]byte, error)
	// ConfigName is the file name the configuration is written to.
	ConfigName() string
	// RunArgs and CheckArgs are the command lines that run the core, or only
	// validate the configuration, with the config at configPath. workDir is
	// the core's data directory.
	RunArgs(configPath, workDir string) []string
	CheckArgs(configPath, workDir string) []string
	// VersionArgs print the core's version; see ParseVersion.
	VersionArgs() []string
}

// Options are the per-run settings shared by every core.
type Options struct {
	// Listen is the core's inbound, TCP and UDP: Shadowsocks 2022 with Key
	// (see Key), which the gate and the engine's own checks connect to.
	Listen netip.AddrPort
	// Key is the inbound's; without one a random key is made, which nobody
	// then has (a configuration only checked, never run).
	Key Key
	// LogLevel is one of debug, info, warn, error, none. Default warn.
	LogLevel string
	// ServerAddr, if set, is dialled instead of the node's server. The engine
	// resolves hostnames itself so a core never needs DNS to reach its own
	// server; TLS keeps the original hostname as SNI.
	ServerAddr string
	// Fragment splits the TLS ClientHello of the connection to the server
	// into pieces, which gets past DPI that blocks by the name it carries.
	// Xray and sing-box support it; mihomo connects without it, and is left
	// out of a chain that has another core (WithFragment).
	Fragment bool

	// Version is the version of the core the config is for, as
	// ParseVersion gives it; empty when not known. A newer core may take
	// an option in a form an older one does not know.
	Version string
}

// DefaultListen is the gate's port: where the TUN layer, or the user's
// programs without it, send their traffic.
var DefaultListen = netip.MustParseAddrPort("127.0.0.1:17890")

func (o Options) withDefaults() Options {
	if !o.Listen.IsValid() {
		o.Listen = DefaultListen
	}
	if o.LogLevel == "" {
		o.LogLevel = "warn"
	}
	if !o.Key.Set() {
		o.Key = NewKey()
	}
	return o
}

// Adapters returns every known core, in the default priority order.
func Adapters() []Adapter { return []Adapter{xray{}, singBox{}, mihomo{}} }

// ByKind returns the adapter for k.
func ByKind(k Kind) (Adapter, bool) {
	for _, a := range Adapters() {
		if a.Kind() == k {
			return a, true
		}
	}
	return nil, false
}

// Compatible returns the kinds from priority (in that order) able to run n.
// This is the auto-swap chain for n.
//
// A node with an outbound of the user's own for a core (node.Node.Override)
// is run by that core alone: another would ignore it and connect somewhere
// else than the user wrote.
func Compatible(n *node.Node, priority []Kind) []Kind {
	var out []Kind
	if len(n.Override) > 0 {
		for _, k := range priority {
			if _, ok := n.Override[string(k)]; !ok {
				continue
			}
			if a, ok := ByKind(k); ok && a.Supports(n) == nil {
				out = append(out, k)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	for _, k := range priority {
		if a, ok := ByKind(k); ok && a.Supports(n) == nil {
			out = append(out, k)
		}
	}
	return out
}

// Feature is a capability a node requires from a core.
type Feature string

const (
	FeatVLESSEncryption  Feature = "vless-encryption"
	FeatVMessAlterID     Feature = "vmess-alterid"
	FeatTCPHTTPHeader    Feature = "tcp-http-header"
	FeatReality          Feature = "reality"
	FeatHysteria2PortHop Feature = "hysteria2-port-hopping"
	featProtocolPrefix           = "protocol:"
	featTransportPrefix          = "transport:"
	featFlowPrefix               = "flow:"
	featSSPluginPrefix           = "ss-plugin:"
)

const (
	// FeatTLSInsecure: certificates are not checked. Xray removed
	// allowInsecure (an error since 2026-06-01).
	FeatTLSInsecure Feature = "tls-insecure"
	// FeatTLSPin: the server's certificate is checked against its SHA-256
	// (node.TLS.PinSHA256). sing-box pins public keys, not certificates.
	FeatTLSPin Feature = "tls-pin"
	// FeatGRPCAuthority: a gRPC transport whose authority (Transport.Host)
	// is not the TLS server name. Only Xray sets it; sing-box and mihomo
	// would send the server's name or address instead, which a CDN
	// fronting the server by that authority does not take.
	FeatGRPCAuthority Feature = "grpc-authority"
	// FeatTrojanPlain: Trojan without TLS (security=none). mihomo always
	// runs Trojan over TLS.
	FeatTrojanPlain Feature = "trojan-no-tls"
)

func protocolFeature(p node.Protocol) Feature { return Feature(featProtocolPrefix + string(p)) }
func transportFeature(n node.Network) Feature { return Feature(featTransportPrefix + string(n)) }

// Requirements lists what a core must support to run n.
func Requirements(n *node.Node) []Feature {
	f := []Feature{protocolFeature(n.Protocol)}
	if n.Flow != "" {
		f = append(f, Feature(featFlowPrefix+n.Flow))
	}
	if n.Encryption != "" {
		f = append(f, FeatVLESSEncryption)
	}
	if n.Protocol == node.VMess && n.AlterID > 0 {
		f = append(f, FeatVMessAlterID)
	}
	if t := n.Transport.Network; t != "" && t != node.NetTCP {
		f = append(f, transportFeature(t))
	}
	if n.Transport.HeaderType == "http" {
		f = append(f, FeatTCPHTTPHeader)
	}
	if t := n.TLS; t != nil {
		// A pin is checked instead of the signature: it makes "insecure"
		// moot.
		switch {
		case t.Reality != nil:
			f = append(f, FeatReality)
		case t.PinSHA256 != "":
			f = append(f, FeatTLSPin)
		case t.Insecure:
			f = append(f, FeatTLSInsecure)
		}
	}
	if t := n.Transport; t.Network == node.NetGRPC && t.Host != "" {
		if _, sni := target(n, Options{}); n.TLS == nil || !strings.EqualFold(t.Host, sni) {
			f = append(f, FeatGRPCAuthority)
		}
	}
	if n.Protocol == node.Trojan && n.TLS == nil {
		f = append(f, FeatTrojanPlain)
	}
	if n.Shadowsocks != nil && n.Shadowsocks.Plugin != "" {
		f = append(f, Feature(featSSPluginPrefix+n.Shadowsocks.Plugin))
	}
	if n.Hysteria2 != nil && n.Hysteria2.Ports != "" {
		f = append(f, FeatHysteria2PortHop)
	}
	return f
}

// UnsupportedError explains why a core cannot run a node.
type UnsupportedError struct {
	Core    Kind
	Feature Feature
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("%s does not support %s", e.Core, e.Feature)
}

// Features lists what core k supports, in the terms Requirements uses:
// "protocol:vless", "transport:ws", "reality" and so on. Plain TCP is
// implied.
func Features(k Kind) []Feature {
	switch k {
	case Xray:
		return slices.Clone(xrayFeatures)
	case SingBox:
		return slices.Clone(singBoxFeatures)
	case Mihomo:
		return slices.Clone(mihomoFeatures)
	}
	return nil
}

func checkSupport(k Kind, supported []Feature, n *node.Node) error {
	for _, f := range Requirements(n) {
		if !slices.Contains(supported, f) {
			return &UnsupportedError{Core: k, Feature: f}
		}
	}
	return nil
}

func features(protocols []node.Protocol, transports []node.Network, extra ...Feature) []Feature {
	var out []Feature
	for _, p := range protocols {
		out = append(out, protocolFeature(p))
	}
	for _, t := range transports {
		out = append(out, transportFeature(t))
	}
	return append(out, extra...)
}

type obj = map[string]any

// target returns the address to dial and the TLS server name for n.
func target(n *node.Node, o Options) (addr, sni string) {
	addr = n.Server
	if o.ServerAddr != "" {
		addr = o.ServerAddr
	}
	if n.TLS != nil {
		sni = n.TLS.ServerName
		if _, err := netip.ParseAddr(n.Server); sni == "" && err != nil {
			sni = n.Server
		}
	}
	return addr, sni
}

// helloOverTCP reports whether n has a TLS ClientHello over TCP to split
// (Options.Fragment): not WireGuard, nor Hysteria2 or TUIC (QUIC), nor
// plain connections, nor XHTTP over HTTP/3 (QUIC).
func helloOverTCP(n *node.Node) bool {
	switch {
	case n.TLS == nil, n.Protocol == node.WireGuard, n.Protocol == node.Hysteria2, n.Protocol == node.TUIC:
		return false
	}
	return n.Transport.Network != node.NetXHTTP || !slices.Contains(n.TLS.ALPN, "h3")
}

// WithFragment narrows chain, a node's cores, to those that split its TLS
// ClientHello, for Options.Fragment: mihomo cannot and would send it whole,
// with the server's name the DPI blocks by in it, so a switch to mihomo
// would look like a dead server. A node without a ClientHello over TCP
// keeps its chain, and so does one that mihomo alone can run (it is
// connected without splitting, as before).
func WithFragment(n *node.Node, chain []Kind) []Kind {
	if !helloOverTCP(n) || !slices.Contains(chain, Mihomo) {
		return chain
	}
	out := slices.DeleteFunc(slices.Clone(chain), func(k Kind) bool { return k == Mihomo })
	if len(out) == 0 {
		return chain
	}
	return out
}

// keepHostName returns n, or a copy of it whose transport names the
// server: with o.ServerAddr the core dials the address the engine resolved
// (so it never needs DNS for its own server), and an HTTP-based transport
// with no host of its own would then send that address as its Host header
// (gRPC: authority), where a CDN or a reverse proxy routing by name answers
// 403 or 404. The name is filled in only when it is what the core would
// have sent dialling the name itself: without TLS, or with TLS whose server
// name is the server's own. A host the node names stays.
func keepHostName(n *node.Node, o Options) *node.Node {
	if o.ServerAddr == "" || o.ServerAddr == n.Server || n.Transport.Host != "" {
		return n
	}
	if _, err := netip.ParseAddr(n.Server); err == nil || n.Server == "" {
		return n // an address already: nothing was resolved
	}
	switch n.Transport.Network {
	case node.NetWS, node.NetHTTPUpgrade, node.NetXHTTP, node.NetHTTP, node.NetGRPC:
	default:
		return n
	}
	if t := n.TLS; t != nil {
		if _, sni := target(n, o); t.Reality != nil || sni != n.Server {
			return n
		}
	}
	c := *n
	c.Transport.Host = n.Server
	return &c
}

func hostPort(host string, port uint16) string {
	return net.JoinHostPort(host, strconv.Itoa(int(port)))
}

func prefixStrings(ps []netip.Prefix) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.String()
	}
	return out
}

// ints avoids []uint8 being encoded as a base64 string.
func ints(b []uint8) []int {
	out := make([]int, len(b))
	for i, v := range b {
		out[i] = int(v)
	}
	return out
}

// sip003Opts parses "obfs=http;obfs-host=example.com;tls" into a map; flags
// without a value become "true".
func sip003Opts(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(s, ";") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			v = "true"
		}
		out[k] = v
	}
	return out
}

// sip003Keys are the plugin options a subscription may set. sing-box's
// v2ray-plugin also reads "cert", a certificate file path, which a core
// running as SYSTEM must not be pointed at by a panel.
var sip003Keys = map[string][]string{
	"obfs-local":   {"obfs", "obfs-host"},
	"v2ray-plugin": {"mode", "host", "path", "tls", "mux", "certRaw"},
}

// sip003Clean keeps the options of plugin that sip003Keys allows, in their
// order; values are kept as written. obfs-local without a mode gets
// obfs=http, its own default, written out: mihomo has none and would not
// start (mihomoPlugin), and both cores must do the same.
func sip003Clean(plugin, opts string) string {
	allowed := sip003Keys[plugin]
	var out []string
	mode := false
	for _, part := range strings.Split(opts, ";") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		if k == "obfs" && plugin == "obfs-local" {
			if v == "" {
				continue
			}
			mode = true
		}
		if slices.Contains(allowed, k) {
			out = append(out, part)
		}
	}
	if plugin == "obfs-local" && !mode {
		out = append([]string{"obfs=" + obfsDefault}, out...)
	}
	return strings.Join(out, ";")
}

// obfsDefault is simple-obfs's mode when a link names none.
const obfsDefault = "http"

var errNoWireGuard = errors.New("wireguard options missing")

// vmessSecurity is the VMess security a core asks for. The client chooses
// it and any server takes aes-128-gcm, while Xray's servers (26.x) refuse
// what sing-box sends for "auto", "none" and "zero", and what mihomo sends
// for "none" and "zero" ("unknown security type"): the server would not
// connect through those cores. The values in replace become aes-128-gcm;
// with none given, "auto" is left to the core.
func vmessSecurity(cipher string, replace ...string) string {
	c := strings.ToLower(strings.TrimSpace(cipher))
	if c == "" {
		c = "auto"
	}
	if slices.Contains(replace, c) {
		return "aes-128-gcm"
	}
	return c
}
