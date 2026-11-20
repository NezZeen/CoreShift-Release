package tunlayer

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
	singservice "github.com/sagernet/sing/service"
	"golang.org/x/net/proxy"
)

// ownerPlatform is Android as GuardApps sees it: it names the connections
// of apps outside the VPN (outside set) OutsideApp. Whatever else sing-box
// asks a platform it has nothing of.
type ownerPlatform struct {
	adapter.PlatformInterface
	outside atomic.Bool
	asked   atomic.Int64
}

func (*ownerPlatform) Initialize(adapter.NetworkManager) error                   { return nil }
func (*ownerPlatform) UsePlatformAutoDetectInterfaceControl() bool               { return false }
func (*ownerPlatform) UsePlatformInterface() bool                                { return false }
func (*ownerPlatform) UsePlatformDefaultInterfaceMonitor() bool                  { return false }
func (*ownerPlatform) UsePlatformNetworkInterfaces() bool                        { return false }
func (*ownerPlatform) UnderNetworkExtension() bool                               { return false }
func (*ownerPlatform) NetworkExtensionIncludeAllNetworks() bool                  { return false }
func (*ownerPlatform) UsePlatformWIFIMonitor() bool                              { return false }
func (*ownerPlatform) UsePlatformNotification() bool                             { return false }
func (*ownerPlatform) UsePlatformNeighborResolver() bool                         { return false }
func (*ownerPlatform) UsePlatformShell() bool                                    { return false }
func (*ownerPlatform) UsePlatformBridge() bool                                   { return false }
func (*ownerPlatform) MyInterfaceAddress() []netip.Addr                          { return nil }
func (*ownerPlatform) ClearDNSCache()                                            {}
func (*ownerPlatform) UsePlatformConnectionOwnerFinder() bool                    { return true }
func (*ownerPlatform) ReadWIFIState(context.Context) adapter.WIFIState           { return adapter.WIFIState{} }
func (*ownerPlatform) TailscaleHostname() string                                 { return "" }
func (*ownerPlatform) CloseNeighborMonitor(adapter.NeighborUpdateListener) error { return nil }

func (p *ownerPlatform) FindConnectionOwner(*adapter.FindConnectionOwnerRequest) (*adapter.ConnectionOwner, error) {
	p.asked.Add(1)
	owner := &adapter.ConnectionOwner{UserId: -1}
	if p.outside.Load() {
		owner.AndroidPackageNames = []string{OutsideApp}
	}
	return owner, nil
}

// TestGuardAppsRefusesOutsideApps runs sing-box, in this process, with the
// route of a guarded platform configuration behind a SOCKS inbound on
// loopback (a local source, as the TUN's address is) instead of the TUN:
// a connection the platform names OutsideApp must not reach anything; one
// of an app of the VPN goes through as before.
func TestGuardAppsRefusesOutsideApps(t *testing.T) {
	site, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	var reached atomic.Int64
	go func() {
		for {
			c, err := site.Accept()
			if err != nil {
				return
			}
			reached.Add(1)
			c.Write([]byte("hello"))
			c.Close()
		}
	}()

	o := baseOptions()
	o.Platform = true
	o.GuardApps = true
	o.DNS.FakeIP = false
	b, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	var cfg obj
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cfg["inbounds"] = []any{obj{"type": "socks", "tag": "in", "listen": "127.0.0.1", "listen_port": port}}
	// Both ways out reach the site directly: only the refusal may stop it.
	cfg["outbounds"] = []any{obj{"type": "direct", "tag": tagDirect}, obj{"type": "direct", "tag": tagProxy, "connect_timeout": "5s"}}
	cfg["log"] = obj{"level": "warn"}
	delete(cfg, "experimental")
	raw, _ := json.Marshal(cfg)

	pl := &ownerPlatform{}
	ctx := include.Context(context.Background())
	ctx = singservice.ContextWith[adapter.PlatformInterface](ctx, pl)
	options, err := sjson.UnmarshalExtendedContext[option.Options](ctx, raw)
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	instance, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	if err := instance.Start(); err != nil {
		t.Fatal(err)
	}
	defer instance.Close()

	dialer, err := proxy.SOCKS5("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), nil, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	fetch := func() (string, error) {
		c, err := dialer.Dial("tcp", site.Addr().String())
		if err != nil {
			return "", err
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		got, err := io.ReadAll(c)
		return string(got), err
	}

	if got, err := fetch(); got != "hello" {
		t.Fatalf("an app of the VPN: got %q, %v", got, err)
	}
	pl.outside.Store(true)
	// sing-box keeps an owner for 200 ms per connection's addresses; a new
	// connection has a port of its own anyway.
	time.Sleep(300 * time.Millisecond)
	before := reached.Load()
	if got, err := fetch(); err == nil || got != "" {
		t.Errorf("an app outside the VPN got through: %q, %v", got, err)
	}
	if reached.Load() != before {
		t.Error("an app outside the VPN reached the site")
	}
	if pl.asked.Load() < 2 {
		t.Errorf("the platform was asked %d times, want each connection", pl.asked.Load())
	}
}
