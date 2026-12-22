package socksgate

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-shadowsocks"
	"github.com/sagernet/sing-shadowsocks/shadowaead_2022"
	"github.com/sagernet/sing/common/buf"
	"github.com/sagernet/sing/common/bufio"
	"github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/common/uot"
	"github.com/sagernet/sing/protocol/socks"

	"coreshift/engine/internal/core"
)

// fakeCore is a Shadowsocks 2022 inbound as the cores run one, TCP and UDP
// on one port: it takes what is sealed with its key, connects TCP
// directly and relays UDP; anything else it closes unanswered.
type fakeCore struct {
	ln    net.Listener
	pc    *net.UDPConn
	key   core.Key
	svc   shadowsocks.Service
	reqs  atomic.Int64 // TCP connections sealed with the key
	conns atomic.Int64 // reqs, counted the same; kept for the tests' words
	mu    sync.Mutex
	open  []io.Closer
}

func startFakeCore(t testing.TB, key core.Key) *fakeCore {
	t.Helper()
	// One port for TCP and UDP, as a core has; a port free for TCP may be
	// one Windows keeps from UDP (its excluded ranges): another is tried.
	var ln net.Listener
	var pc *net.UDPConn
	var err error
	for range 20 {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		if pc, err = net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort(ln.Addr().String()))); err == nil {
			break
		}
		ln.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeCore{ln: ln, pc: pc, key: key}
	f.svc, err = shadowaead_2022.NewServiceWithPassword(key.Method, key.Password, 60, (*fakeHandler)(f), nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			f.track(c)
			go func() {
				defer c.Close()
				f.svc.NewConnection(context.Background(), c, metadata.Metadata{Source: metadata.SocksaddrFromNet(c.RemoteAddr())})
			}()
		}
	}()
	go func() {
		src := bufio.NewPacketConn(pc)
		for {
			b := buf.NewPacket()
			n, from, err := pc.ReadFromUDPAddrPort(b.FreeBytes())
			if err != nil {
				b.Release()
				return
			}
			b.Truncate(n)
			if f.svc.NewPacket(context.Background(), src, b, metadata.Metadata{Source: metadata.SocksaddrFromNetIP(from)}) != nil {
				b.Release()
			}
		}
	}()
	t.Cleanup(f.stop)
	return f
}

func (f *fakeCore) track(c io.Closer) {
	f.mu.Lock()
	f.open = append(f.open, c)
	f.mu.Unlock()
}

func (f *fakeCore) addr() netip.AddrPort { return netip.MustParseAddrPort(f.ln.Addr().String()) }

func (f *fakeCore) target() Target { return Target{Addr: f.addr(), Key: f.key} }

// stop closes the port and every connection, as a core killed.
func (f *fakeCore) stop() {
	f.ln.Close()
	f.pc.Close()
	f.mu.Lock()
	for _, c := range f.open {
		c.Close()
	}
	f.mu.Unlock()
}

type fakeHandler fakeCore

func (h *fakeHandler) NewConnection(_ context.Context, c net.Conn, md metadata.Metadata) error {
	f := (*fakeCore)(h)
	f.conns.Add(1)
	f.reqs.Add(1)
	up, err := net.Dial("tcp", md.Destination.String())
	if err != nil {
		return err
	}
	defer up.Close()
	relay(c, up, new(atomic.Int64), new(atomic.Int64))
	return nil
}

// NewPacketConnection sends each datagram to its destination and passes
// the answers back.
func (h *fakeHandler) NewPacketConnection(_ context.Context, c N.PacketConn, _ metadata.Metadata) error {
	f := (*fakeCore)(h)
	out, err := net.ListenUDP("udp", nil)
	if err != nil {
		return err
	}
	f.track(out)
	f.track(c)
	defer out.Close()
	go func() {
		b := make([]byte, 65536)
		for {
			n, from, err := out.ReadFromUDPAddrPort(b)
			if err != nil {
				return
			}
			pkt := buf.NewPacket()
			pkt.Resize(128, 0)
			pkt.Write(b[:n])
			if c.WritePacket(pkt, metadata.SocksaddrFromNetIP(from)) != nil {
				return
			}
		}
	}()
	for {
		pkt := buf.NewPacket()
		dst, err := c.ReadPacket(pkt)
		if err != nil {
			pkt.Release()
			return nil
		}
		out.WriteToUDPAddrPort(pkt.Bytes(), dst.AddrPort())
		pkt.Release()
	}
}

func (h *fakeHandler) NewError(context.Context, error) {}

// socksAnswer greets the port at addr as a SOCKS5 client does and returns
// what comes back within half a second, if anything.
func socksAnswer(addr netip.AddrPort) ([]byte, bool) {
	c, err := net.DialTimeout("tcp", addr.String(), time.Second)
	if err != nil {
		return nil, false
	}
	defer c.Close()
	c.Write([]byte{5, 2, 0, 2})
	c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	b := make([]byte, 16)
	n, _ := c.Read(b)
	return b[:n], n > 0
}

func newGate(t testing.TB, cfg Config) *Gate {
	t.Helper()
	if !cfg.Listen.IsValid() {
		cfg.Listen = netip.MustParseAddrPort("127.0.0.1:0")
	}
	g, err := Listen(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	return g
}

func webServer(t testing.TB) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") }))
	t.Cleanup(srv.Close)
	return srv
}

func get(proxy *url.URL, target string) error {
	tr := &http.Transport{DisableKeepAlives: true}
	core.SetProxy(tr, proxy)
	c := &http.Client{Timeout: 5 * time.Second, Transport: tr}
	resp, err := c.Get(target)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err == nil && string(b) != "hello" {
		err = fmt.Errorf("got %q", b)
	}
	return err
}

var (
	clientAuth = core.SOCKSAuth{User: "tun", Pass: "client-secret"}
	coreKey    = core.NewKey()
)

// With credentials, as on Android without the VPN, a client without them
// or with wrong ones gets nowhere.
func TestCredentialsRequired(t *testing.T) {
	web := webServer(t)
	f := startFakeCore(t, coreKey)
	g := newGate(t, Config{Auth: clientAuth})
	g.SetTarget(f.target())
	for name, a := range map[string]core.SOCKSAuth{
		"none":  {},
		"wrong": {User: clientAuth.User, Pass: "wrong"},
	} {
		if err := get(a.ProxyURL(g.Addr()), web.URL); err == nil {
			t.Errorf("%s credentials: let through", name)
		}
	}
	if err := get(clientAuth.ProxyURL(g.Addr()), web.URL); err != nil {
		t.Fatalf("with the credentials: %v", err)
	}
	// The gate connects to the core while a client greets, but only an
	// authenticated client's request gets there.
	if n := f.reqs.Load(); n != 1 {
		t.Errorf("the core got %d requests, want only the authenticated client's", n)
	}
}

// Without the TUN layer the gate is the proxy of the user's programs:
// open, while the core behind it still requires its credentials.
func TestOpenGate(t *testing.T) {
	web := webServer(t)
	f := startFakeCore(t, coreKey)
	g := newGate(t, Config{Auth: clientAuth, Open: true})
	g.SetTarget(f.target())
	if err := get(core.SOCKSAuth{}.ProxyURL(g.Addr()), web.URL); err != nil {
		t.Fatalf("without credentials: %v", err)
	}
	// A program set up with some user and password of its own.
	if err := get(core.SOCKSAuth{User: "x", Pass: "y"}.ProxyURL(g.Addr()), web.URL); err != nil {
		t.Fatalf("with other credentials: %v", err)
	}
	if err := get(core.SOCKSAuth{}.ProxyURL(f.addr()), web.URL); err == nil {
		t.Error("the core itself let in a SOCKS client")
	}
}

// With a key, behind the TUN layer, the gate takes Shadowsocks 2022 with it,
// TCP and UDP, and says nothing to anything else: a program scanning the
// loopback ports finds no proxy there.
func TestKeyedGate(t *testing.T) {
	web := webServer(t)
	f := startFakeCore(t, coreKey)
	key := core.NewKey()
	g := newGate(t, Config{Key: key})
	g.SetTarget(f.target())
	in := core.Inbound{Addr: g.Addr(), Key: key}
	if err := get(in.URL(), web.URL); err != nil {
		t.Fatalf("with the key: %v", err)
	}
	for name, u := range map[string]*url.URL{
		"another key":        core.Inbound{Addr: g.Addr(), Key: core.NewKey()}.URL(),
		"the core's":         core.Inbound{Addr: g.Addr(), Key: coreKey}.URL(),
		"SOCKS":              core.SOCKSAuth{}.ProxyURL(g.Addr()),
		"SOCKS, credentials": clientAuth.ProxyURL(g.Addr()),
		"HTTP":               {Scheme: "http", Host: g.Addr().String()},
	} {
		if err := get(u, web.URL); err == nil {
			t.Errorf("%s: let through", name)
		}
	}
	if b, ok := socksAnswer(g.Addr()); ok {
		t.Errorf("answered a SOCKS greeting: % x", b)
	}
	if n := f.reqs.Load(); n != 1 {
		t.Errorf("the core got %d connections, want the keyed client's only", n)
	}

	// UDP, as sing-box's Shadowsocks outbound sends it to the gate: over
	// TCP (UDP over TCP, version 2). The gate opens no UDP port.
	if c, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(g.Addr())); err == nil {
		c.Close()
	} else {
		t.Logf("the gate's port number is taken for UDP too, by someone: %v", err)
	}
	echo := udpEcho(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tc, err := in.Dial(ctx, metadata.Socksaddr{Fqdn: uot.MagicAddress})
	if err != nil {
		t.Fatal(err)
	}
	pc, err := (&uot.Client{}).DialConn(tc, false, metadata.SocksaddrFromNetIP(echo))
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	pc.SetDeadline(time.Now().Add(5 * time.Second))
	for i, size := range []int{0, 0, 0, 100, 1200, 1400} {
		msg := fmt.Sprintf("ping %d", i)
		if size > 0 {
			msg = fmt.Sprintf("%0*d", size, i)
		}
		if _, err := pc.WriteTo([]byte(msg), net.UDPAddrFromAddrPort(echo)); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 2048)
		n, _, err := pc.ReadFrom(b)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(b[:n]); got != "echo:"+msg {
			t.Fatalf("got %q", got)
		}
	}
}

// UDP goes as the TUN layer sends it: sing's SOCKS client associates
// through the gate and talks to the relay the core named.
func TestUDPAssociate(t *testing.T) {
	echo := udpEcho(t)
	f := startFakeCore(t, coreKey)
	g := newGate(t, Config{Auth: clientAuth})
	g.SetTarget(f.target())

	dst := metadata.ParseSocksaddr(echo.String())
	client := socks.NewClient(N.SystemDialer, metadata.ParseSocksaddr(g.Addr().String()), socks.Version5, clientAuth.User, clientAuth.Pass)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pc, err := client.ListenPacket(ctx, dst)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	pc.SetDeadline(time.Now().Add(5 * time.Second))
	for i := range 3 {
		msg := fmt.Sprintf("ping %d", i)
		if _, err := pc.WriteTo([]byte(msg), dst.UDPAddr()); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 2048)
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(buf[:n]); got != "echo:"+msg {
			t.Fatalf("got %q", got)
		}
	}

	// Without the gate's credentials there is no association.
	bad := socks.NewClient(N.SystemDialer, metadata.ParseSocksaddr(g.Addr().String()), socks.Version5, "", "")
	if pc, err := bad.ListenPacket(ctx, dst); err == nil {
		pc.Close()
		t.Error("associated without credentials")
	}
}

// A swap: the connections to the old core are closed, new ones reach the
// new core, and one made while no core runs waits for the next.
func TestSwap(t *testing.T) {
	web := webServer(t)
	a, b := startFakeCore(t, coreKey), startFakeCore(t, core.NewKey())
	g := newGate(t, Config{Auth: clientAuth})
	g.SetTarget(a.target())

	// A connection held open through the first core.
	held, err := net.Dial("tcp", g.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	held.Write(append([]byte{5, 1, 2, 1, byte(len(clientAuth.User))}, append([]byte(clientAuth.User), append([]byte{byte(len(clientAuth.Pass))}, clientAuth.Pass...)...)...))
	webAt := netip.MustParseAddrPort(strings.TrimPrefix(web.URL, "http://"))
	held.Write(appendAddr([]byte{5, 1, 0}, webAt))
	reply := make([]byte, 4+10)
	if _, err := io.ReadFull(held, reply); err != nil || !bytes.Equal(reply[:6], []byte{5, 2, 1, 0, 5, 0}) {
		t.Fatalf("handshake %v %x", err, reply)
	}
	waitFor(t, "connected to a", func() bool { return a.conns.Load() == 1 })

	// The core stops: until the next is up, a client waits.
	g.SetTarget(Target{})
	a.stop()
	held.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := held.Read(make([]byte, 1)); err == nil {
		t.Error("the connection to the stopped core stayed open")
	}
	errc := make(chan error, 1)
	go func() { errc <- get(clientAuth.ProxyURL(g.Addr()), web.URL) }()
	time.Sleep(300 * time.Millisecond)
	g.SetTarget(b.target())
	if err := <-errc; err != nil {
		t.Fatalf("a connection made during the swap: %v", err)
	}
	if err := get(clientAuth.ProxyURL(g.Addr()), web.URL); err != nil {
		t.Fatalf("after the swap: %v", err)
	}
	if b.reqs.Load() != 2 {
		t.Errorf("the new core got %d requests", b.reqs.Load())
	}
}

// With no core for longer than Wait the client is told so.
func TestNoCore(t *testing.T) {
	g := newGate(t, Config{Auth: clientAuth, Wait: 200 * time.Millisecond})
	err := get(clientAuth.ProxyURL(g.Addr()), "http://example.invalid/")
	if err == nil || !strings.Contains(err.Error(), "general") && !strings.Contains(err.Error(), "failure") {
		t.Fatalf("err = %v", err)
	}
}

// The port stays the gate's through any number of swaps, and closing frees
// it and every connection.
func TestPortHeldThroughSwaps(t *testing.T) {
	g := newGate(t, Config{Auth: clientAuth})
	for i := range 20 {
		f := startFakeCore(t, coreKey)
		g.SetTarget(f.target())
		g.SetTarget(Target{})
		f.stop()
		if ln, err := net.Listen("tcp", g.Addr().String()); err == nil {
			ln.Close()
			t.Fatalf("swap %d: another listener took the port", i)
		}
	}
	// Nor does one asking to share the port: on Windows SO_REUSEADDR
	// would let it in beside a socket that does not forbid it.
	lc := net.ListenConfig{Control: reuse}
	if ln, err := lc.Listen(context.Background(), "tcp", g.Addr().String()); err == nil {
		ln.Close()
		t.Fatal("a listener asking to share the port took it")
	}
	addr := g.Addr()
	idle, err := net.Dial("tcp", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	waitFor(t, "a session", func() bool { return g.Sessions() == 1 })
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	if g.Sessions() != 0 {
		t.Error("sessions left after Close")
	}
	ln, err := net.Listen("tcp", addr.String())
	if err != nil {
		t.Fatalf("the port is not free after Close: %v", err)
	}
	ln.Close()
}

func waitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: never happened", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
