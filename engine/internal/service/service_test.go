package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/dnsguard"
	"coreshift/engine/internal/ping"
	"coreshift/engine/internal/proc"
	"coreshift/engine/internal/ruleset"
	"coreshift/engine/internal/serverroute"
	"coreshift/engine/internal/store"
	"coreshift/engine/internal/subscription"
	"coreshift/engine/internal/supervisor"
	"coreshift/engine/internal/tunlayer"
)

var fakeCore string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakecore")
	if err != nil {
		panic(err)
	}
	fakeCore = filepath.Join(dir, "fakecore"+exe())
	// A test binary built elsewhere, run where there is no Go (a network
	// namespace rig), is handed one built along with it.
	if p := os.Getenv("CORESHIFT_FAKECORE"); p != "" {
		fakeCore = p
	} else {
		build := exec.Command("go", "build", "-o", fakeCore, "../supervisor/testdata/fakecore")
		build.Stdout, build.Stderr = os.Stdout, os.Stderr
		if err := build.Run(); err != nil {
			panic("building fakecore: " + err.Error())
		}
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func exe() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func installCores(t *testing.T) map[core.Kind]string {
	t.Helper()
	src, err := os.ReadFile(fakeCore)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bins := map[core.Kind]string{}
	for _, k := range []core.Kind{core.Xray, core.SingBox, core.Mihomo} {
		p := filepath.Join(dir, string(k)+exe())
		if err := os.WriteFile(p, src, 0o755); err != nil {
			t.Fatal(err)
		}
		bins[k] = p
	}
	return bins
}

func freePort(t *testing.T) netip.AddrPort {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return netip.MustParseAddrPort(ln.Addr().String())
}

// callLog records the order in which the fakes are used.
type callLog struct {
	mu    sync.Mutex
	calls []string
}

func (l *callLog) add(s string) {
	l.mu.Lock()
	l.calls = append(l.calls, s)
	l.mu.Unlock()
}

func (l *callLog) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.calls)
}

// before reports whether a occurs, and occurs before b, after position from.
func (l *callLog) before(from int, a, b string) bool {
	calls := l.get()[from:]
	ia, ib := slices.Index(calls, a), slices.Index(calls, b)
	return ia >= 0 && (ib < 0 || ia < ib)
}

type fakeGuard struct {
	log      *callLog
	applyErr error
	onApply  func() // runs as the guard applies
	mu       sync.Mutex
	applied  *dnsguard.Config
}

func (g *fakeGuard) Apply(_ context.Context, cfg dnsguard.Config) error {
	g.log.add("dns.apply")
	if g.onApply != nil {
		g.onApply()
	}
	if g.applyErr != nil {
		return g.applyErr
	}
	g.mu.Lock()
	g.applied = &cfg
	g.mu.Unlock()
	return nil
}

func (g *fakeGuard) Revert(context.Context) error {
	g.log.add("dns.revert")
	g.mu.Lock()
	g.applied = nil
	g.mu.Unlock()
	return nil
}

func (g *fakeGuard) Recover(context.Context) error { g.log.add("dns.recover"); return nil }

func (g *fakeGuard) active() *dnsguard.Config {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.applied
}

type fakeTUN struct {
	log      *callLog
	startErr error
	// failStarts, when set, fails only that many Starts with startErr and
	// then lets them through: an outage that ends after the first attempt,
	// however long that attempt takes.
	failStarts int
	// refuseErr fails Start while IPv6 is refused, as a system that will
	// not give the interface IPv6 does.
	refuseErr error
	hang      bool // Start waits until cancelled
	// starting, when set, runs as Start begins: an adapter that takes its
	// time to come up.
	starting func()
	mu       sync.Mutex
	opts     tunlayer.Options
	inst     *fakeInstance
}

func (f *fakeTUN) Start(ctx context.Context, o tunlayer.Options) (TUNInstance, error) {
	f.log.add("tun.start")
	if f.starting != nil {
		f.starting()
	}
	f.mu.Lock()
	err := f.startErr
	if err != nil && f.failStarts > 0 {
		if f.failStarts--; f.failStarts == 0 {
			f.startErr = nil
		}
	}
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if f.refuseErr != nil && o.RefuseIPv6 {
		return nil, f.refuseErr
	}
	if f.hang {
		// Like an adapter Windows has not freed yet: only cancelling ends it.
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opts = o
	f.inst = &fakeInstance{log: f.log, exited: make(chan struct{})}
	return f.inst, nil
}

func (f *fakeTUN) instance() *fakeInstance {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.inst
}

type fakeInstance struct {
	log    *callLog
	once   sync.Once
	exited chan struct{}
}

func (i *fakeInstance) Exited() <-chan struct{} { return i.exited }
func (i *fakeInstance) ExitError() error        { return errors.New("tun exited: wintun failed") }
func (i *fakeInstance) Stop()                   { i.log.add("tun.stop"); i.once.Do(func() { close(i.exited) }) }
func (i *fakeInstance) crash()                  { i.once.Do(func() { close(i.exited) }) }

type harness struct {
	mu      sync.Mutex
	lookups []netip.AddrPort // the resolver of each server lookup
	// routes are the host routes the route fakes hold (Config.routeAdd);
	// routeErr makes routeAdd fail, as where routes cannot be managed.
	routes   []serverroute.Route
	routeErr error
	// routeGW is the gateway the route fakes route by: a change is a change
	// of network under the connection (followServerRoute).
	routeGW netip.Addr

	svc    *Service
	log    *callLog
	tun    *fakeTUN
	guard  *fakeGuard
	listen netip.AddrPort
	events <-chan Event
	// offline takes the device's network away (Config.netUp).
	offline atomic.Bool
	// network names the device's network (Config.netName); "" by default,
	// which tells the journal nothing.
	network atomic.Value
}

func (h *harness) netName() string {
	n, _ := h.network.Load().(string)
	return n
}

// serviceDataDir is a data folder for a service under test. Not
// t.TempDir: rule-set downloads the service started may still be writing
// into it when the test ends, and t.TempDir's cleanup then fails the test
// ("directory not empty"). This one is removed once they are done, within
// a second, or left to the system's temporary folder.
func serviceDataDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "coreshift-service-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 20 && os.RemoveAll(dir) != nil; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	})
	return dir
}

func newHarness(t *testing.T, mutate func(*Config)) *harness {
	t.Helper()
	log := &callLog{}
	h := &harness{log: log, tun: &fakeTUN{log: log}, guard: &fakeGuard{log: log}, listen: freePort(t), routeGW: netip.MustParseAddr("192.0.2.1")}
	cfg := Config{
		DataDir:  serviceDataDir(t),
		Binaries: installCores(t),
		Listen:   h.listen,
		Options: Options{
			Health: supervisor.Health{
				URL: "http://health.test/generate_204", Interval: 100 * time.Millisecond,
				Timeout: time.Second, Failures: 2,
			},
			TUN: true,
		},
		guard: h.guard,
		tun:   h.tun,
		resolvers: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("192.0.2.53")}, nil
		},
		// Not the computer's own.
		domains: func(context.Context, string) ([]string, error) { return nil, nil },
		lookup: func(_ context.Context, _ string, server netip.AddrPort) (netip.Addr, error) {
			h.mu.Lock()
			h.lookups = append(h.lookups, server)
			h.mu.Unlock()
			return netip.MustParseAddr("198.51.100.7"), nil
		},
		// No real pings from tests.
		physical: func() (ping.Bind, error) { return ping.Bind{}, errors.New("no network in tests") },
		icmpPing: func(context.Context, netip.Addr, ping.Bind) (time.Duration, error) {
			return 0, errors.New("unreachable")
		},
		tcpPing: func(context.Context, netip.AddrPort, ping.Bind) (time.Duration, error) {
			return 0, errors.New("unreachable")
		},
		// No public DNS-over-HTTPS resolvers either.
		dohLookup: func(context.Context, string, ping.Bind) ([]netip.Addr, error) {
			return nil, errors.New("no DNS over HTTPS in tests")
		},
		// No real routes from tests: deterministic fakes instead, so the
		// tests run the same with and without administrator rights.
		routeAdd: func(ip netip.Addr) (serverroute.Route, error) {
			log.add("route.add " + ip.String())
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.routeErr != nil {
				return serverroute.Route{}, h.routeErr
			}
			r := serverroute.Route{IP: ip, Gateway: h.routeGW, IfName: "test0", IfIndex: 1}
			h.routes = append(slices.DeleteFunc(h.routes, func(x serverroute.Route) bool { return x.IP == ip }), r)
			return r, nil
		},
		routeWant: func(ip netip.Addr) (serverroute.Route, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return serverroute.Route{IP: ip, Gateway: h.routeGW, IfName: "test0", IfIndex: 1}, nil
		},
		routeDel: func(r serverroute.Route) error {
			log.add("route.del " + r.IP.String())
			h.mu.Lock()
			defer h.mu.Unlock()
			h.routes = slices.DeleteFunc(h.routes, func(x serverroute.Route) bool { return x.IP == r.IP })
			return nil
		},
		// No speedtest.net from tests: the speed test goes to speedURL.
		ookla: noOokla,
		// No second geolocation service for the leak test either.
		leakGeo: []exitGeoSource{},
		netUp:   func() bool { return !h.offline.Load() },
		// Not the computer's own network: netinfo_test.go names its own.
		netName:   func() string { return h.netName() },
		netPoll:   50 * time.Millisecond,
		netSettle: 200 * time.Millisecond,
		// No rule sets from the internet either: the built-in ones go stale,
		// and refreshing them went out through the fake core and then
		// directly, writing into DataDir after the test had ended.
		fetchRuleSet: func(context.Context, string, *url.URL) ([]byte, error) {
			return nil, errors.New("no rule set downloads in tests")
		},
	}
	if mutate != nil {
		mutate(&cfg)
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	var unsubscribe func()
	h.events, unsubscribe = svc.Subscribe(false)
	t.Cleanup(func() {
		svc.Disconnect()
		unsubscribe()
	})
	return h
}

func (h *harness) connect(t *testing.T, link string) error {
	t.Helper()
	n, err := subscription.ParseLink(link)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return h.svc.Connect(ctx, n)
}

// browse sends requests through the SOCKS port, as the TUN layer would
// the device's, until stop is called or the test ends: traffic for the
// counters.
func (h *harness) browse(t *testing.T) (stop func()) {
	t.Helper()
	done := make(chan struct{})
	stopped := make(chan struct{})
	var once sync.Once
	stop = func() {
		once.Do(func() {
			close(done)
			<-stopped
		})
	}
	t.Cleanup(stop)
	tr := &http.Transport{DisableKeepAlives: true}
	core.SetProxy(tr, h.svc.proxyURL())
	c := &http.Client{Timeout: 2 * time.Second, Transport: tr}
	go func() {
		defer close(stopped)
		for {
			select {
			case <-done:
				return
			default:
			}
			if resp, err := c.Get("http://health.test/generate_204"); err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			} else {
				time.Sleep(10 * time.Millisecond)
			}
		}
	}()
	return stop
}

func (h *harness) waitState(t *testing.T, want State, timeout time.Duration) Status {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if st := h.svc.Status(); st.State == want {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("state never became %s; status %+v, calls %v", want, h.svc.Status(), h.log.get())
	return Status{}
}

const trojanLink = "trojan://pw@203.0.113.5:443?sni=t.example.com#Trojan"

func TestConnectOrderAndDisconnect(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	st := h.svc.Status()
	if st.State != Connected || st.Core != core.Xray || !st.TUN {
		t.Fatalf("status = %+v", st)
	}
	if !h.log.before(0, "tun.start", "dns.apply") {
		t.Errorf("TUN must be up before DNS is redirected: %v", h.log.get())
	}

	o := h.tun.opts
	if o.Upstream != h.listen || o.DNS.Direct != "192.0.2.53" || len(o.BypassAddresses) > 0 {
		t.Errorf("tun options = %+v", o)
	}
	if !slices.Contains(h.log.get(), "route.add 203.0.113.5") {
		t.Errorf("the server must be routed around the tunnel: %v", h.log.get())
	}
	for _, bin := range h.svc.cfg.Binaries {
		if !filepath.IsAbs(bin) || !slices.Contains(o.BypassProcesses, bin) {
			t.Errorf("core %s must bypass the TUN by absolute path: %v", bin, o.BypassProcesses)
		}
	}
	g := h.guard.active()
	if g == nil || g.Interface != tunlayer.DefaultInterface || !slices.Equal(g.Servers, []netip.Addr{netip.MustParseAddr("172.19.0.2")}) {
		t.Errorf("dns guard = %+v", g)
	}

	mark := len(h.log.get())
	h.svc.Disconnect()
	if !h.log.before(mark, "dns.revert", "tun.stop") {
		t.Errorf("DNS must be restored before the TUN goes down: %v", h.log.get()[mark:])
	}
	if st := h.svc.Status(); st.State != Idle {
		t.Errorf("after disconnect: %+v", st)
	}
	if proc.PortOpen(h.listen) {
		t.Error("core still running after disconnect")
	}
}

func TestDNSFailureRollsBack(t *testing.T) {
	h := newHarness(t, nil)
	h.guard.applyErr = errors.New("access denied")
	err := h.connect(t, trojanLink)
	if err == nil || !strings.Contains(err.Error(), "redirect system DNS") {
		t.Fatalf("err = %v", err)
	}
	if !slices.Contains(h.log.get(), "tun.stop") || proc.PortOpen(h.listen) {
		t.Errorf("TUN and core must be stopped: %v", h.log.get())
	}
	if st := h.svc.Status(); st.State != Failed || !strings.Contains(st.Error, "access denied") {
		t.Errorf("status = %+v", st)
	}
}

func TestTUNFailureStopsCore(t *testing.T) {
	h := newHarness(t, nil)
	h.tun.startErr = errors.New("wintun: access denied")
	if err := h.connect(t, trojanLink); err == nil {
		t.Fatal("expected an error")
	}
	if slices.Contains(h.log.get(), "dns.apply") {
		t.Error("DNS must not be redirected without a TUN")
	}
	if proc.PortOpen(h.listen) {
		t.Error("core left running")
	}
}

func TestTUNCrashRestoresDNS(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	mark := len(h.log.get())
	h.tun.instance().crash()
	st := h.waitState(t, Failed, 5*time.Second)
	if !strings.Contains(st.Error, "TUN layer stopped") || !strings.Contains(st.Error, "wintun failed") {
		t.Errorf("error = %q", st.Error)
	}
	if !slices.Contains(h.log.get()[mark:], "dns.revert") || h.guard.active() != nil {
		t.Errorf("DNS not restored after the TUN died: %v", h.log.get()[mark:])
	}
	if proc.PortOpen(h.listen) {
		t.Error("core left running")
	}
}

// A TUN layer that dies while connecting, here as DNS is redirected into
// it, fails the connection: never "connected", and the DNS is given back.
func TestTUNDyingWhileConnectingIsNoSuccess(t *testing.T) {
	h := newHarness(t, nil)
	h.guard.onApply = func() { h.tun.instance().crash() }
	err := h.connect(t, trojanLink)
	if err == nil || !strings.Contains(err.Error(), "TUN layer stopped") {
		t.Fatalf("err = %v", err)
	}
	for {
		select {
		case e := <-h.events:
			if e.Kind == "state" && e.State == Connected {
				t.Fatal("reported connected")
			}
			continue
		default:
		}
		break
	}
	if st := h.svc.Status(); st.State != Failed {
		t.Errorf("status = %+v", st)
	}
	if h.guard.active() != nil || proc.PortOpen(h.listen) {
		t.Errorf("DNS or core left behind: %v", h.log.get())
	}
}

func TestAllCoresFailingRestoresDNS(t *testing.T) {
	t.Setenv("FAKECORE_XRAY", "crash-after:700ms")
	t.Setenv("FAKECORE_SING_BOX", "crash-start")
	t.Setenv("FAKECORE_MIHOMO", "crash-start")
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	st := h.waitState(t, Failed, 10*time.Second)
	if !strings.Contains(st.Error, "every compatible core failed") {
		t.Errorf("error = %q", st.Error)
	}
	calls := h.log.get()
	if !slices.Contains(calls, "dns.revert") || !slices.Contains(calls, "tun.stop") || h.guard.active() != nil {
		t.Errorf("not torn down: %v", calls)
	}
}

// Every core dies while the TUN layer comes up: the connection ends
// failed, not «connected» with a TUN that sends all traffic nowhere.
func TestCoresDyingWhileTUNStartsFailTheConnection(t *testing.T) {
	t.Setenv("FAKECORE_XRAY", "crash-after:200ms")
	h := newHarness(t, func(c *Config) { c.Options.Mode, c.Options.ManualCore = supervisor.Manual, core.Xray })
	h.tun.starting = func() {
		// Up only once the supervisor has given up.
		for deadline := time.Now().Add(15 * time.Second); h.svc.sup.Status().State != supervisor.Failed; {
			if time.Now().After(deadline) {
				t.Error("the core never failed")
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	err := h.connect(t, trojanLink)
	if err == nil || !strings.Contains(err.Error(), "every compatible core failed") || !strings.Contains(err.Error(), "xray: ") {
		t.Errorf("Connect: %v", err)
	}
	st := h.svc.Status()
	if st.State != Failed || !strings.Contains(st.Error, "every compatible core failed") {
		t.Errorf("status = %+v", st)
	}
	calls := h.log.get()
	if !slices.Contains(calls, "tun.stop") || h.guard.active() != nil || proc.PortOpen(h.listen) {
		t.Errorf("not torn down: %v", calls)
	}
}

func TestHostnameResolvedBeforeConnecting(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, "trojan://pw@vpn.example.com:443#Named"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.log.get(), "route.add 198.51.100.7") {
		t.Errorf("the resolved address must be routed around the tunnel: %v", h.log.get())
	}
	cfg, err := os.ReadFile(filepath.Join(h.svc.cfg.DataDir, "work", "xray", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg), `"198.51.100.7"`) || !strings.Contains(string(cfg), `"vpn.example.com"`) {
		t.Errorf("core must dial the IP and keep the name as SNI:\n%s", cfg)
	}
}

func TestMissingSystemResolverFallsBack(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.resolvers = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no adapters") }
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if h.tun.opts.DNS.Direct != "1.1.1.1" {
		t.Errorf("direct DNS = %q", h.tun.opts.DNS.Direct)
	}
	for {
		select {
		case e := <-h.events:
			if e.Kind == "dns" && strings.Contains(e.Error, "системный DNS не найден (no adapters)") {
				return
			}
		case <-time.After(time.Second):
			t.Fatal("no warning event about the missing resolver")
		}
	}
}

func TestSOCKSOnlyMode(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.TUN = false })
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if st := h.svc.Status(); st.State != Connected || st.TUN {
		t.Errorf("status = %+v", st)
	}
	if calls := h.log.get(); slices.Contains(calls, "tun.start") || slices.Contains(calls, "dns.apply") {
		t.Errorf("TUN or DNS touched in SOCKS mode: %v", calls)
	}
}

func TestReconnectReplacesConnection(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if err := h.connect(t, "trojan://pw@203.0.113.9:443?sni=t.example.com#Second"); err != nil {
		t.Fatal(err)
	}
	st := h.svc.Status()
	if st.State != Connected || st.Node != "Second" {
		t.Fatalf("status = %+v", st)
	}
	calls := h.log.get()
	if n := countOf(calls, "tun.start"); n != 1 || countOf(calls, "tun.stop") != 0 {
		t.Errorf("a switch of servers keeps the TUN layer: %v", calls)
	}
	// The route around the tunnel moved to the new server, with the system's
	// DNS redirected all along (no dns.revert between the connections).
	first, second := slices.Index(calls, "route.add 203.0.113.5"), slices.Index(calls, "route.add 203.0.113.9")
	if first < 0 || second < first {
		t.Errorf("each server routed around the tunnel: %v", calls)
	} else if slices.Contains(calls[first:second], "dns.revert") {
		t.Errorf("DNS must stay redirected across a switch: %v", calls)
	}
}

// The network changes under the connection without going away (another
// gateway): the route to the server follows, the TUN layer stays.
func TestServerRouteFollowsTheGateway(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	moved := netip.MustParseAddr("192.0.2.99")
	h.mu.Lock()
	h.routeGW = moved
	h.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		routes := slices.Clone(h.routes)
		h.mu.Unlock()
		if len(routes) == 1 && routes[0].Gateway == moved {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the route did not follow the gateway: %+v", routes)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if log := h.log.get(); countOf(log, "tun.start") != 1 || countOf(log, "tun.stop") != 0 {
		t.Errorf("the TUN layer stays: %v", log)
	}
	if st := h.svc.Status(); st.State != Connected {
		t.Errorf("status = %+v", st)
	}
}

// Once the DNS guard is on, the system names no resolver of its own (Linux
// with resolv.conf rewritten): a switch of servers still keeps the TUN
// layer, built from what was looked up before the guard.
func TestSwitchKeepsTUNWhenTheGuardHidesTheResolvers(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	h := newHarness(t, func(c *Config) {
		c.resolvers = func(context.Context, string) ([]netip.Addr, error) {
			mu.Lock()
			defer mu.Unlock()
			if calls++; calls == 1 {
				return []netip.Addr{netip.MustParseAddr("192.0.2.53")}, nil
			}
			return nil, nil
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if err := h.connect(t, "trojan://pw@203.0.113.9:443?sni=t.example.com#Second"); err != nil {
		t.Fatal(err)
	}
	log := h.log.get()
	if countOf(log, "tun.start") != 1 || countOf(log, "tun.stop") != 0 {
		t.Errorf("the layer is kept across the switch: %v", log)
	}
	if got := h.tun.opts.DNS.Direct; got != "192.0.2.53" {
		t.Errorf("direct DNS = %q, want the one looked up before the guard", got)
	}
}

// Where a host route cannot be managed the TUN layer carries the server in
// its own options, and a switch of servers restarts the layer.
func TestSwitchRestartsTUNWhereRoutesAreNotManaged(t *testing.T) {
	h := newHarness(t, nil)
	h.mu.Lock()
	h.routeErr = errors.New("no routes here")
	h.mu.Unlock()
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.tun.opts.BypassAddresses, []netip.Prefix{netip.MustParsePrefix("203.0.113.5/32")}) {
		t.Fatalf("bypass = %v", h.tun.opts.BypassAddresses)
	}
	if err := h.connect(t, "trojan://pw@203.0.113.9:443?sni=t.example.com#Second"); err != nil {
		t.Fatal(err)
	}
	calls := h.log.get()
	if n := countOf(calls, "tun.start"); n != 2 || countOf(calls, "tun.stop") != 1 {
		t.Errorf("the layer carries the server: a switch restarts it: %v", calls)
	}
	if !slices.Equal(h.tun.opts.BypassAddresses, []netip.Prefix{netip.MustParsePrefix("203.0.113.9/32")}) {
		t.Errorf("bypass = %v", h.tun.opts.BypassAddresses)
	}
}

func countOf(s []string, v string) int {
	n := 0
	for _, x := range s {
		if x == v {
			n++
		}
	}
	return n
}

func TestAdapterRaceIsRecognised(t *testing.T) {
	race := errors.New("tun exited (exit status 1): FATAL[0015] start service: start inbound/tun[tun-in]: configure tun interface: (create adapter: Cannot create a file when that file already exists. | open existing adapter: Element not found.)")
	if !isAdapterRace(race) {
		t.Error("the Wintun race was not recognised")
	}
	if !isAdapterRace(errors.New("tun exited (exit status 1): FATAL[0000] start service: start inbound/tun[tun-in]: configure tun interface: set ipv4 address: The object already exists.")) {
		t.Error("the address race was not recognised")
	}
	if isAdapterRace(errors.New("tun exited (exit status 1): FATAL decode config: unknown field")) {
		t.Error("a config error was taken for the race")
	}
}

// upstreamSet stands for SagerNet's copy of the set at rawURL: the
// built-in one.
func upstreamSet(rawURL string) ([]byte, error) {
	b, _, ok := ruleset.Baseline(strings.TrimSuffix(path.Base(rawURL), ".srs"))
	if !ok {
		return nil, errors.New("no such set")
	}
	return b, nil
}

func noBaseline(string) ([]byte, time.Time, bool) { return nil, time.Time{}, false }

func TestRussiaDirectUsesBuiltInRuleSets(t *testing.T) {
	fetched := false
	h := newHarness(t, func(c *Config) {
		c.DNS.RussiaDirect = true
		c.ruleSetBaseline = func(tag string) ([]byte, time.Time, bool) {
			b, _, ok := ruleset.Baseline(tag)
			return b, time.Now().Add(-time.Hour), ok
		}
		c.fetchRuleSet = func(_ context.Context, rawURL string, _ *url.URL) ([]byte, error) {
			// Only a set this build does not carry is looked for.
			if _, _, ok := ruleset.Baseline(strings.TrimSuffix(path.Base(rawURL), ".srs")); ok {
				fetched = true
			}
			return nil, errors.New("offline")
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	o := h.tun.opts
	h.tun.mu.Unlock()
	// geosite-ru-blocked, if this build carries it.
	wantProxy := 1
	if _, _, ok := ruleset.Baseline("geosite-ru-blocked"); ok {
		wantProxy++
	}
	if len(o.DNS.DirectRuleSets) != 1 || len(o.DNS.DirectIPRuleSets) != 1 || len(o.DNS.ProxyRuleSets) != wantProxy || len(o.DNS.PinnedRuleSets) != 1 {
		t.Fatalf("dns options = %+v", o.DNS)
	}
	got, err := os.ReadFile(o.DNS.DirectIPRuleSets[0].Path)
	want, _, _ := ruleset.Baseline("geoip-ru")
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("geoip-ru on disk is not the built-in copy: %v", err)
	}
	if fetched {
		t.Error("a fresh built-in copy was downloaded again")
	}
}

func TestRussiaDirectDownloadsRuleSets(t *testing.T) {
	var mu sync.Mutex
	var via []string
	h := newHarness(t, func(c *Config) {
		c.DNS.RussiaDirect = true
		c.ruleSetBaseline = noBaseline
		c.fetchRuleSet = func(_ context.Context, rawURL string, proxy *url.URL) ([]byte, error) {
			mu.Lock()
			if proxy == nil {
				via = append(via, "direct")
			} else {
				via = append(via, proxy.Host)
				// The core's inbound takes only its credentials.
				if p, ok := proxy.User.Password(); !ok || p == "" || proxy.User.Username() == "" {
					via[len(via)-1] += " without credentials"
				}
			}
			mu.Unlock()
			if proxy == nil {
				return nil, errors.New("blocked")
			}
			return upstreamSet(rawURL)
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	o := h.tun.opts
	h.tun.mu.Unlock()
	if !slices.Contains(o.DNS.HomeSuffixes, "xn--p1ai") || !slices.Contains(o.DNS.DirectSuffixes, "2ip.io") || len(o.DNS.DirectRuleSets) != 1 || len(o.DNS.DirectIPRuleSets) != 1 ||
		len(o.DNS.ProxyRuleSets) != 2 || o.DNS.ProxyRuleSets[0].Tag != "geosite-category-media-ru-blocked" || o.DNS.ProxyRuleSets[1].Tag != "geosite-ru-blocked" ||
		len(o.DNS.PinnedRuleSets) != 1 || o.DNS.PinnedRuleSets[0].Tag != "geosite-google" {
		t.Fatalf("dns options = %+v", o.DNS)
	}
	if _, err := os.Stat(o.DNS.DirectIPRuleSets[0].Path); err != nil {
		t.Errorf("rule set not on disk: %v", err)
	}
	if via[0] != h.listen.String() {
		t.Errorf("first download went via %s, want the core's SOCKS %s", via[0], h.listen)
	}

	// Already on disk: no more downloads.
	n := len(via)
	h.svc.Disconnect()
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if len(via) != n {
		t.Errorf("downloaded again: %v", via[n:])
	}
}

func TestRussiaDirectWithoutRuleSetsStillConnects(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.DNS.RussiaDirect = true
		c.ruleSetBaseline = noBaseline
		c.fetchRuleSet = func(context.Context, string, *url.URL) ([]byte, error) {
			return []byte("<html>blocked</html>"), nil
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	o := h.tun.opts
	h.tun.mu.Unlock()
	if !slices.Contains(o.DNS.HomeSuffixes, "ru") || len(o.DNS.DirectRuleSets)+len(o.DNS.DirectIPRuleSets)+len(o.DNS.ProxyRuleSets)+len(o.DNS.PinnedRuleSets) != 0 {
		t.Errorf("dns options = %+v", o.DNS)
	}
	warned := false
	for len(h.events) > 0 {
		if e := <-h.events; e.Kind == "rules" && strings.Contains(e.Error, "not a rule set") {
			warned = true
		}
	}
	if !warned {
		t.Error("no warning about the missing rule sets")
	}
}

func TestIPv6Tunnel(t *testing.T) {
	for _, hostV6 := range []bool{false, true} {
		h := newHarness(t, func(c *Config) {
			c.IPv6 = true
			c.hostIPv6 = func() bool { return hostV6 }
			c.ipv6Off = func() bool { return false } // whatever the test machine has
		})
		if err := h.connect(t, trojanLink); err != nil {
			t.Fatal(err)
		}
		h.tun.mu.Lock()
		o := h.tun.opts
		h.tun.mu.Unlock()
		if o.Address6 != tunlayer.DefaultAddress6 || o.DNS.DirectIPv4Only == hostV6 {
			t.Errorf("host IPv6 %v: address6 %v, direct IPv4-only %v", hostV6, o.Address6, o.DNS.DirectIPv4Only)
		}
		h.svc.Disconnect()
	}

	// IPv6 off: the tunnel does not carry it, but takes it to refuse it,
	// rather than letting it go around (on Windows it did, with the
	// host's real address).
	h := newHarness(t, func(c *Config) { c.ipv6Off = func() bool { return false } })
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	defer h.tun.mu.Unlock()
	if o := h.tun.opts; o.Address6.IsValid() || !o.RefuseIPv6 {
		t.Errorf("IPv6 off: address6 %v, refused %v", o.Address6, o.RefuseIPv6)
	}
}

// A system that will not give the interface IPv6, though ipv6Off did not
// see it, still connects: IPv4-only, as with IPv6 off in the system.
func TestIPv6RefusedFallsBackToIPv4Only(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.ipv6Off = func() bool { return false } })
	h.tun.refuseErr = errors.New("tun exited: FATAL start inbound/tun[tun-in]: configure tun interface: set ipv6 address: Element not found.")
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	defer h.tun.mu.Unlock()
	if o := h.tun.opts; o.Address6.IsValid() || o.RefuseIPv6 {
		t.Errorf("after the refusal: address6 %v, refused %v", o.Address6, o.RefuseIPv6)
	}
	n := 0
	for _, c := range h.log.get() {
		if c == "tun.start" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("TUN started %d times, want 2", n)
	}
}

// With IPv6 switched off in the system (Linux: disable_ipv6), the TUN
// interface cannot take an IPv6 address, so the tunnel is IPv4-only even
// with the setting on.
func TestIPv6TunnelSystemOff(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.IPv6 = true
		c.ipv6Off = func() bool { return true }
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	defer h.tun.mu.Unlock()
	if h.tun.opts.Address6.IsValid() || h.tun.opts.RefuseIPv6 {
		t.Errorf("IPv6 off in the system, yet the tunnel got %v (refused %v)", h.tun.opts.Address6, h.tun.opts.RefuseIPv6)
	}
}

func TestTrafficEvents(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, hy2Link); err != nil {
		t.Fatal(err)
	}
	h.browse(t)
	var last Event
	deadline := time.After(10 * time.Second)
	for last.Down < 2000 {
		select {
		case e := <-h.events:
			if e.Kind == kindTraffic {
				last = e
			}
		case <-deadline:
			t.Fatalf("no growing traffic, last %+v", last)
		}
	}
	if last.DownRate <= 0 || last.Up <= 0 {
		t.Errorf("traffic event %+v", last)
	}
	// The graph is replayed to a UI opened later, and forgotten on disconnect.
	replay, stop := h.svc.Subscribe(true)
	found := false
	for len(replay) > 0 {
		if e := <-replay; e.Kind == kindTraffic {
			found = true
		}
	}
	stop()
	if !found {
		t.Error("traffic not replayed")
	}
	h.svc.Disconnect()
	replay, stop = h.svc.Subscribe(true)
	defer stop()
	for len(replay) > 0 {
		if e := <-replay; e.Kind == kindTraffic {
			t.Fatal("traffic of an ended connection replayed")
		}
	}
}

// With the device idle the traffic is sampled seldom; back in use, at once.
func TestTrafficWhileIdle(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.trafficEvery, c.trafficIdleEvery = 50*time.Millisecond, 600*time.Millisecond })
	if err := h.connect(t, hy2Link); err != nil {
		t.Fatal(err)
	}
	count := func(d time.Duration) (n int) {
		end := time.After(d)
		for {
			select {
			case e := <-h.events:
				if e.Kind == kindTraffic {
					n++
				}
			case <-end:
				return n
			}
		}
	}
	if n := count(500 * time.Millisecond); n < 5 {
		t.Fatalf("%d traffic events in 0.5 s in use", n)
	}
	h.svc.SetBackground(true)
	if !h.svc.Background() {
		t.Fatal("not in the background")
	}
	count(100 * time.Millisecond) // a sample under way
	if n := count(time.Second); n > 2 {
		t.Errorf("%d traffic events in 1 s while idle, want 1 or 2", n)
	}
	// Just after an idle sample, the next would be 600 ms away.
	next := func() time.Time {
		for {
			select {
			case e := <-h.events:
				if e.Kind == kindTraffic {
					return time.Now()
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no traffic event")
			}
		}
	}
	next()
	h.svc.SetBackground(false)
	woke := time.Now()
	if d := next().Sub(woke); d > 300*time.Millisecond {
		t.Errorf("the first sample came %v after waking", d)
	}
}

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.14.3", "1.14.2", true},
		{"1.14.2", "1.14.2", false},
		{"26.3.27", "26.10.1", false},
		{"26.10.1", "26.3.27", true},
		{"1.15.0", "1.15.0-beta.3", true},
		{"1.15.0-beta.3", "1.14.2", true},
		{"v1.19.31", "1.19.30", true},
	} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestRoutingSettingsReachTheTunnel(t *testing.T) {
	set := store.Defaults()
	set.Routing.Mode = store.RouteSelected
	set.Routing.RussiaDirect = true
	set.Routing.ProxyDomains = []string{"youtube.com"}
	set.Routing.ProxyIPs = []string{"91.108.4.0/22", "203.0.113.9"}
	set.Routing.ProxyApps = []string{"Telegram.exe"}
	set.Routing.DirectIPs = []string{"10.8.0.0/16"}
	set.Routing.BlockDomains = []string{"ads.example"}
	o := OptionsFromSettings(set)
	fetched := false
	h := newHarness(t, func(c *Config) {
		c.Options.Selective, c.Options.ProxyDomains, c.Options.ProxyIPs = o.Selective, o.ProxyDomains, o.ProxyIPs
		c.Options.ProxyApps, c.Options.DirectIPs, c.Options.BlockDomains = o.ProxyApps, o.DirectIPs, o.BlockDomains
		c.DNS.RussiaDirect = o.DNS.RussiaDirect
		c.fetchRuleSet = func(context.Context, string, *url.URL) ([]byte, error) {
			fetched = true
			return nil, errors.New("not needed")
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	got := h.tun.opts
	h.tun.mu.Unlock()
	if !got.Selective || !slices.Equal(got.DNS.ProxySuffixes, []string{"youtube.com"}) || !slices.Equal(got.DNS.BlockSuffixes, []string{"ads.example"}) ||
		!slices.Equal(got.ProxyApps, []string{"Telegram.exe"}) {
		t.Errorf("tun options = %+v", got)
	}
	wantIPs := []netip.Prefix{netip.MustParsePrefix("91.108.4.0/22"), netip.MustParsePrefix("203.0.113.9/32")}
	if !slices.Equal(got.ProxyIPs, wantIPs) || !slices.Equal(got.DirectIPs, []netip.Prefix{netip.MustParsePrefix("10.8.0.0/16")}) {
		t.Errorf("addresses = %v, %v", got.ProxyIPs, got.DirectIPs)
	}
	// Only the selected traffic uses the tunnel, so the Russian lists are
	// of no use.
	if fetched || len(got.DNS.DirectRuleSets) > 0 || len(got.DNS.HomeSuffixes) > 0 || len(got.DNS.PinnedSuffixes) > 0 {
		t.Errorf("Russian preset applied in selective mode: fetched %v, %+v", fetched, got.DNS)
	}
}

func TestServerNamesBypassFakeIPs(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, "trojan://pw@server.example:443?sni=t.example.com#Named"); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	before := slices.Clone(h.lookups)
	h.mu.Unlock()
	if len(before) == 0 || before[0].IsValid() {
		t.Fatalf("before the tunnel the system resolver is right: %v", before)
	}

	// While connected, e.g. for the servers' pings, the tunnel would answer
	// the system resolver with fake addresses.
	if _, err := h.svc.serverAddr(context.Background(), "other.example"); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	last := h.lookups[len(h.lookups)-1]
	h.mu.Unlock()
	if last != netip.MustParseAddrPort("172.19.0.2:53") {
		t.Errorf("while connected, lookups went to %v, want the TUN layer's resolver", last)
	}

	h.svc.Disconnect()
	h.svc.serverAddr(context.Background(), "other.example")
	h.mu.Lock()
	last = h.lookups[len(h.lookups)-1]
	h.mu.Unlock()
	if last.IsValid() {
		t.Errorf("after disconnecting, lookups still go to %v", last)
	}
}

// Android keeps the app outside its VPN: the TUN layer's resolver is out of
// its reach, and the system's gives real addresses anyway.
func TestServerNamesOutsideTheVPN(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.AppOutsideVPN = true })
	if err := h.connect(t, "trojan://pw@server.example:443?sni=t.example.com#Named"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.serverAddr(context.Background(), "other.example"); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	last := h.lookups[len(h.lookups)-1]
	h.mu.Unlock()
	if last.IsValid() {
		t.Errorf("while connected, lookups went to %v, want the system's resolver", last)
	}
}

func TestNativeIPv6(t *testing.T) {
	for in, want := range map[string]bool{
		"2a02:6b8::1":                      true,
		"2001:0:c612:9:1435:764:53ec:fffe": false, // Teredo
		"2002:c000:204::1":                 false, // 6to4
		"fdfd::1a67:51dd":                  false, // unique local, e.g. Radmin VPN
		"fe80::1":                          false,
		"192.0.2.1":                        false,
	} {
		if got := nativeIPv6(netip.MustParseAddr(in)); got != want {
			t.Errorf("nativeIPv6(%s) = %v, want %v", in, got, want)
		}
	}
}

// TestLookupHostThroughServer resolves through a DNS server of the test's
// own, the way server names are looked up while connected.
func TestLookupHostThroughServer(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			q := buf[:n]
			// The question ends after the name's labels and type and
			// class; anything after it (the resolver's EDNS record) is
			// not echoed.
			end := 12
			for end < n && q[end] != 0 {
				end += int(q[end]) + 1
			}
			end += 5
			if end > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(q[end-4:])
			// Header: same ID, response + recursion available, one
			// question; one answer only for A queries.
			resp := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:end]...)
			if qtype == 1 {
				resp[7] = 1
				resp = append(resp, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 203, 0, 113, 77)
			}
			pc.WriteTo(resp, from)
		}
	}()
	server := netip.MustParseAddrPort(pc.LocalAddr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ip, err := lookupHost(ctx, "node9.example.test", server)
	if err != nil || ip != netip.MustParseAddr("203.0.113.77") {
		t.Fatalf("lookup = %v, %v", ip, err)
	}
}

func TestNetworkChangeReconnects(t *testing.T) {
	var mu sync.Mutex
	resolvers := []netip.Addr{netip.MustParseAddr("192.0.2.53")}
	set := func(a ...netip.Addr) { mu.Lock(); resolvers = a; mu.Unlock() }
	h := newHarness(t, func(c *Config) {
		c.netInterval = 10 * time.Millisecond
		c.resolvers = func(context.Context, string) ([]netip.Addr, error) {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(resolvers), nil
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	starts := func() int { return countOf(h.log.get(), "tun.start") }

	// Offline for a moment: nothing to follow yet.
	set()
	time.Sleep(100 * time.Millisecond)
	// Another adapter joins; the resolver in use is still there.
	set(netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.53"))
	time.Sleep(100 * time.Millisecond)
	if n := starts(); n != 1 {
		t.Fatalf("reconnected without a network change: %v", h.log.get())
	}

	set(netip.MustParseAddr("198.51.100.53"))
	deadline := time.Now().Add(5 * time.Second)
	for starts() < 2 || h.svc.Status().State != Connected {
		if time.Now().After(deadline) {
			t.Fatalf("no reconnect after the network changed: %v, %+v", h.log.get(), h.svc.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.tun.mu.Lock()
	direct := h.tun.opts.DNS.Direct
	h.tun.mu.Unlock()
	if direct != "198.51.100.53" {
		t.Errorf("direct DNS after the change = %s", direct)
	}

	// After a disconnect a network change is none of its business.
	h.svc.Disconnect()
	set(netip.MustParseAddr("203.0.113.53"))
	time.Sleep(100 * time.Millisecond)
	if n := starts(); n != 2 || h.svc.Status().State != Idle {
		t.Errorf("acted after disconnect: %d starts, %+v", n, h.svc.Status())
	}
}

func TestResolverOfAnotherTunnelIsSkipped(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.resolvers = func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("172.19.0.2"), netip.MustParseAddr("192.0.2.53")}, nil
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if d := h.tun.opts.DNS.Direct; d != "192.0.2.53" {
		t.Errorf("direct DNS = %s", d)
	}
}

// A router announcing an IPv6 link-local resolver (Android on a home Wi-Fi
// lists it first, its zone stripped or not): the TUN layer could not dial
// it without the interface, so it takes the next one.
func TestLinkLocalResolverIsSkipped(t *testing.T) {
	for _, first := range []string{"fe80::52ff:20ff:feb4:407b", "fe80::52ff:20ff:feb4:407b%wlan0"} {
		t.Run(first, func(t *testing.T) {
			h := newHarness(t, func(c *Config) {
				c.resolvers = func(context.Context, string) ([]netip.Addr, error) {
					return []netip.Addr{netip.MustParseAddr(first), netip.MustParseAddr("192.168.1.1")}, nil
				}
			})
			if err := h.connect(t, trojanLink); err != nil {
				t.Fatal(err)
			}
			o := h.tun.opts
			if o.DNS.Direct != "192.168.1.1" {
				t.Errorf("direct DNS = %s", o.DNS.Direct)
			}
			if !slices.Equal(o.LANResolvers, []netip.Addr{netip.MustParseAddr("192.168.1.1")}) {
				t.Errorf("LAN resolvers = %v", o.LANResolvers)
			}
		})
	}
	// Only a link-local one: the fallback, as with none.
	h := newHarness(t, func(c *Config) {
		c.resolvers = func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("fe80::1")}, nil
		}
	})
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	if d := h.tun.opts.DNS.Direct; d != "1.1.1.1" {
		t.Errorf("direct DNS = %s", d)
	}
}

func TestNoiseLines(t *testing.T) {
	for _, l := range []string{
		"+0400 2026-09-27 02:05:44 ERROR [612468618 83ms] dns: lookup failed for cookie.ads.example: (exchange4: NXDOMAIN | exchange6: NXDOMAIN)",
		"+0400 2026-09-27 02:05:44 ERROR [612468618 84ms] router: lookup cookie.ads.example: (exchange4: NXDOMAIN | exchange6: NXDOMAIN)",
		"ERROR [0012] [3012218906 12.22s] connection: connection download closed: close tcp [fdfe:dcba:9876::1]:43444->[fc00::78]:443: endpoint not connected",
		"ERROR [4901] [3143972750 0ms] connection: report handshake success: connection refused",
	} {
		if !noiseLine(l) {
			t.Errorf("not noise: %s", l)
		}
	}
	if noiseLine("ERROR [3035781270 5.30s] connection: open connection to 198.51.100.14:80 using outbound/direct[direct]: dial tcp 198.51.100.14:80: i/o timeout") {
		t.Error("a failed connection is not noise")
	}
}

// «Подробно»: the journal keeps the lines it leaves out as harmless, and the
// cores tell more (log level info); off again, the lines are left out.
func TestVerboseJournalKeepsNoise(t *testing.T) {
	const noise = "ERROR [4901] [3143972750 0ms] connection: report handshake success: connection refused"
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	logged := func() bool {
		h.svc.Log("tun", noise)
		h.svc.logs.flushAll()
		for _, e := range eventsFor(h, 100*time.Millisecond) {
			if e.Kind == "log" && strings.Contains(e.Line, "report handshake success") {
				return true
			}
		}
		return false
	}
	if logged() {
		t.Fatal("a harmless line was told by default")
	}
	o := h.svc.Options()
	o.Verbose = true
	h.svc.SetOptions(o)
	if !logged() {
		t.Fatal("a verbose journal left the line out")
	}
	if h.svc.Status().Pending {
		t.Error("the journal's verbosity asked for a reconnect")
	}
	if lvl := o.policy().LogLevel; lvl != "info" {
		t.Errorf("cores' log level = %q, want info", lvl)
	}
	if lvl := (Options{}).policy().LogLevel; lvl != "" {
		t.Errorf("default log level = %q", lvl)
	}
}

// Android's "all apps but these" with no app chosen yet is all apps: the
// connection is not marked for a reconnect; once an app is left out, it is.
func TestAppFilterWithoutAppsIsNoChange(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	o := h.svc.Options()
	o.AppFilter, o.FilterApps = store.AppsExclude, nil
	h.svc.SetOptions(o)
	if h.svc.Status().Pending {
		t.Error("«Кроме выбранных» with nothing chosen asked for a reconnect")
	}
	o.AppFilter, o.FilterApps = store.AppsAll, []string{"org.example.app"}
	h.svc.SetOptions(o)
	if h.svc.Status().Pending {
		t.Error("apps picked for a filter that is off asked for a reconnect")
	}
	o.AppFilter = store.AppsExclude
	h.svc.SetOptions(o)
	if !h.svc.Status().Pending {
		t.Error("an app left out of the VPN did not ask for a reconnect")
	}
}

// sing-box's "missing fakeip record" after a restart reads as what it is,
// grouped like any repeating line.
func TestStaleFakeIPInWords(t *testing.T) {
	if !staleFakeIP("ERROR [3337761335 0ms] router: missing fakeip record, try enable experimental.cache_file") {
		t.Fatal("not recognised")
	}
	h := newHarness(t, nil)
	for range 3 {
		h.svc.Log("tun", "ERROR [3337761335 0ms] router: missing fakeip record, try enable experimental.cache_file")
	}
	h.svc.logs.flushAll()
	n := 0
	for _, e := range eventsFor(h, 100*time.Millisecond) {
		if e.Kind != "log" {
			continue
		}
		if strings.Contains(e.Line, "missing fakeip") {
			t.Errorf("raw line told: %s", e.Line)
		}
		if strings.HasPrefix(e.Line, "программа обратилась по адресу Fake-IP") {
			n++
		}
	}
	if n == 0 {
		t.Error("the words were not told")
	}
}

// A flood of the cores' output does not push the connection's own events
// out of what a UI opened late is shown.
func TestHubKeepsEventsPastALogFlood(t *testing.T) {
	h := newHub()
	h.publish(Event{Kind: "state", State: Connected})
	for i := range 2000 {
		h.publish(Event{Kind: "log", Source: "xray", Line: "line " + strconv.Itoa(i)})
	}
	ch, stop := h.subscribe(true)
	defer stop()
	found := false
	for len(ch) > 0 {
		if e := <-ch; e.Kind == "state" {
			found = true
		}
	}
	if !found {
		t.Fatal("the connected state was pushed out by the cores' output")
	}
}
