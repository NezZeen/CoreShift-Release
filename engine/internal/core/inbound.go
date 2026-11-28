package core

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"time"

	"github.com/sagernet/sing-shadowsocks/shadowaead_2022"
	M "github.com/sagernet/sing/common/metadata"
)

// Key is a Shadowsocks 2022 method and its key (base64): what the cores'
// inbound, and the gate in front of them with the TUN layer, take
// connections with instead of SOCKS.
//
// A SOCKS port answers whoever connects, credentials or not: a program on
// the device that scans the loopback ports finds every one of them, and
// learns that a proxy runs (on Android, an app the user keeps out of the
// VPN too). A Shadowsocks 2022 port answers nothing, not even an error, to
// what was not sealed with its key, and the key is new for every start.
type Key struct {
	Method   string
	Password string
}

// KeyMethod is the cipher of Key: AES where the processor has it in
// hardware, ChaCha20 on 32-bit ARM, which mostly has not.
func KeyMethod() string {
	if runtime.GOARCH == "arm" {
		return "2022-blake3-chacha20-poly1305"
	}
	return "2022-blake3-aes-128-gcm"
}

// NewKey returns a random key for KeyMethod.
func NewKey() Key {
	m := KeyMethod()
	n := 16
	if m == "2022-blake3-chacha20-poly1305" {
		n = 32
	}
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return Key{Method: m, Password: base64.StdEncoding.EncodeToString(b)}
}

// Set reports whether there is a key.
func (k Key) Set() bool { return k.Password != "" }

// String keeps the key out of logs that print the struct.
func (k Key) String() string {
	if !k.Set() {
		return "no key"
	}
	return k.Method + " (key hidden)"
}

// GoString is String, for %#v.
func (k Key) GoString() string { return k.String() }

// Inbound is a Shadowsocks 2022 port on loopback, TCP and UDP: a core's, or
// the gate's with the TUN layer.
type Inbound struct {
	Addr netip.AddrPort
	Key  Key
}

// Valid reports whether there is an inbound.
func (in Inbound) Valid() bool { return in.Addr.IsValid() }

// String keeps the key out of logs that print the struct.
func (in Inbound) String() string { return "inbound " + in.Addr.String() + " (key hidden)" }

// GoString is String, for %#v.
func (in Inbound) GoString() string { return in.String() }

// inboundScheme is the URL scheme of Inbound.URL.
const inboundScheme = "ss2022"

// URL is the inbound as the proxy of the service's HTTP clients (see
// SetProxy): the key is in it, so it must never be printed.
func (in Inbound) URL() *url.URL {
	return &url.URL{Scheme: inboundScheme, Host: in.Addr.String(), User: url.UserPassword(in.Key.Method, in.Key.Password)}
}

// InboundOf reads an Inbound.URL back; false for any other URL.
func InboundOf(u *url.URL) (Inbound, bool) {
	if u == nil || u.Scheme != inboundScheme || u.User == nil {
		return Inbound{}, false
	}
	ap, err := netip.ParseAddrPort(u.Host)
	if err != nil {
		return Inbound{}, false
	}
	pass, _ := u.User.Password()
	return Inbound{Addr: ap, Key: Key{Method: u.User.Username(), Password: pass}}, true
}

// Dial connects to destination through the inbound.
func (in Inbound) Dial(ctx context.Context, destination M.Socksaddr) (net.Conn, error) {
	method, err := shadowaead_2022.NewWithPassword(in.Key.Method, in.Key.Password, nil)
	if err != nil {
		return nil, err
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", in.Addr.String())
	if err != nil {
		return nil, err
	}
	sc, err := method.DialConn(c, destination)
	if err != nil {
		c.Close()
		return nil, err
	}
	return sc, nil
}

// DialContext is Dial for net/http: TCP to addr, "host:port".
func (in Inbound) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	switch network {
	case "tcp", "tcp4", "tcp6":
	default:
		return nil, errors.New("core: the inbound carries TCP here, not " + network)
	}
	dst := M.ParseSocksaddr(addr)
	if !dst.IsValid() {
		return nil, errors.New("core: bad address " + addr)
	}
	return in.Dial(ctx, dst)
}

// SetProxy makes tr go through proxy: an Inbound.URL, dialled through
// itself, or a SOCKS or HTTP proxy, for net/http. nil leaves tr direct.
func SetProxy(tr *http.Transport, proxy *url.URL) {
	if proxy == nil {
		return
	}
	if in, ok := InboundOf(proxy); ok {
		tr.Proxy = nil
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			return in.DialContext(ctx, network, addr)
		}
		return
	}
	tr.Proxy = http.ProxyURL(proxy)
}
