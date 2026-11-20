package service

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/dnsguard"
	"coreshift/engine/internal/dnsprobe"
	"coreshift/engine/internal/ping"
	"coreshift/engine/internal/selfupdate"
	"coreshift/engine/internal/serverroute"
	"coreshift/engine/internal/store"
	"coreshift/engine/internal/supervisor"
)

type DNSSettings struct {
	// Remote resolves proxied names through the tunnel.
	Remote string
	// Direct resolves direct names and bootstraps; empty means the system
	// resolver captured just before connecting.
	Direct         string
	FakeIP         bool
	DirectSuffixes []string
	// RussiaDirect sends Russian sites direct: .ru/.su/.рф plus the geosite
	// and geoip rule sets, downloaded on first use.
	RussiaDirect bool
	// RussiaAbroad sends the preset's names direct only where they resolve
	// into geoip-ru: a Russian site hosted abroad goes through the tunnel
	// (tunlayer.DNSOptions.HomeSuffixes).
	RussiaAbroad    bool
	BlockBrowserDoH bool
	BlockDoT        bool
	// Strict also disables Windows' smart multi-homed name resolution.
	Strict bool
}

// Options are what the user can change while the service runs. New values
// take effect on the next Connect.
type Options struct {
	Priority             []core.Kind
	Mode                 supervisor.Mode
	ManualCore           core.Kind
	Health               supervisor.Health
	ReturnToPrimaryAfter time.Duration
	// LatencyTest is store.LatencyProxy (the desktop's default) or
	// store.LatencyPing (Android's).
	LatencyTest string
	// Fragment splits the TLS ClientHello to get past DPI.
	Fragment bool
	// Verbose is store.LogSettings.Verbose.
	Verbose bool
	// SwitchServer moves to another server of the subscription when the
	// connected one does not answer (store.CoreSettings.SwitchServer).
	SwitchServer bool
	// NoBatterySaving keeps the pace of a screen that is on while a
	// phone's screen is off or it saves its battery: «Экономия батареи»
	// off (store.Settings.BatterySaving, power.go). It applies at once.
	NoBatterySaving bool
	// KillSwitch keeps the TUN layer and the DNS redirect up, refusing the
	// traffic, when the connection fails (store.Settings.KillSwitch,
	// killswitch.go). It is read when a failure comes, not at connection.
	KillSwitch bool

	// TUN routes all system traffic through the tunnel and guards DNS.
	// Without it only the SOCKS port is served.
	TUN bool
	// IPv6 gives the tunnel an IPv6 address too, so IPv6 traffic goes
	// through it. Without it the TUN refuses IPv6 (tunlayer RefuseIPv6),
	// so it goes neither through the tunnel nor around it.
	IPv6 bool
	DNS  DNSSettings
	// DirectApps are executable names whose traffic bypasses the tunnel.
	DirectApps []string
	// DirectIPs bypass the tunnel too; see tunlayer.Options.
	DirectIPs []netip.Prefix
	// The proxy lists always go through the tunnel; with Selective they are
	// the only traffic that does.
	ProxyDomains []string
	ProxyIPs     []netip.Prefix
	ProxyApps    []string
	Selective    bool
	// BlockDomains are refused.
	BlockDomains []string
	// AppFilter and FilterApps choose the Android apps that use the VPN
	// (store.Routing).
	AppFilter  string
	FilterApps []string
	// Rules are the user's own rules, Geo where their categories come
	// from, and BlockAds refuses ads (store.Routing).
	Rules    []store.Rule
	Geo      store.GeoSource
	BlockAds bool
	// SystemProxy, ProxyAuth and ProxyOpenHTTP are store.ProxySettings:
	// the proxy without the TUN layer (proxymode.go).
	SystemProxy   bool
	ProxyAuth     core.SOCKSAuth
	ProxyOpenHTTP bool
}

type Config struct {
	// Options are the initial options; with a Store they come from its
	// settings instead.
	Options

	DataDir  string
	Binaries map[core.Kind]string
	// Listen is the SOCKS port of the active core.
	Listen netip.AddrPort

	// Store, if set, provides settings, subscriptions and the selected node.
	Store *store.Store
	// TUNUnavailable, if set, is why TUN mode cannot work here, e.g. missing
	// privileges: a message code (engine/internal/msg, "tun.unavailable.*").
	// Connecting with TUN on then fails saying it; the API names it in
	// "tun_unavailable_code" and words it in "tun_unavailable".
	TUNUnavailable string
	// SelfUpdate lets the service update CoreShift: only the installed
	// service of a release build may run an installer over itself.
	SelfUpdate bool
	// SelfUpdateOff, with SelfUpdate false, says why, for the UI: Linux
	// leaves updates to its package manager. Empty means a development
	// build.
	SelfUpdateOff string
	// AnnounceUpdates, with SelfUpdate false, still looks for new releases
	// and reports them (UpdateAvailable) without downloading anything:
	// Linux, where the package manager installs them.
	AnnounceUpdates bool
	// InstallUpdate, if set, hands a verified update to the system's
	// installer, which asks the user (Android): nothing installs by
	// itself, and an update the user declined is offered again.
	InstallUpdate func(path string) error
	// FirstUpdateCheck is how long after the start updates are first
	// looked for; 0 means 2 minutes.
	FirstUpdateCheck time.Duration

	// Hooks for embedding the service in an app (Android); nil means the
	// desktop implementation.
	//
	// TUNLayer runs the TUN + DNS layer.
	TUNLayer TUNLayer
	// SystemResolvers lists the resolvers of the network the device is on.
	SystemResolvers func(ctx context.Context, exclude string) ([]netip.Addr, error)
	// SearchDomains lists the network's own domains (its DNS suffix and
	// search list), whose names its resolver answers.
	SearchDomains func(ctx context.Context, exclude string) ([]string, error)
	// PhysicalBind says how pings of servers leave the device, outside the
	// tunnel.
	PhysicalBind func() (ping.Bind, error)
	// HostIPv6 reports whether the device has IPv6 of its own.
	HostIPv6 func() bool
	// NetworkUp reports whether the device has a network at all (see
	// netwatch.go); on Android from ConnectivityManager. nil means a
	// default route outside the tunnel (ping.HasDefaultRoute).
	NetworkUp func() bool
	// NetworkName names the interface of the device's network, for the
	// journal (Android's from ConnectivityManager). nil means the default
	// route's (ping.DefaultRouteInterface).
	NetworkName func() string
	// AppOutsideVPN: the platform keeps the app outside its VPN (Android),
	// so the daemon's own lookups of servers go to the system's resolver
	// even while connected; the TUN layer's is out of its reach.
	AppOutsideVPN bool
	// NotificationSpeed: the platform shows the speed in a notification
	// of its own (Android), so the traffic keeps its pace while the app's
	// windows are hidden, and a hidden window, which shows nothing at all
	// (the app in the background), gets no traffic events (views.go).
	NotificationSpeed bool
	// TUNLookup resolves a name the way apps inside the VPN do, through
	// the TUN layer's DNS, for the DNS leak test. nil means the system's
	// resolver as another program would use it (systemLookup).
	TUNLookup func(ctx context.Context, host string) ([]netip.Addr, error)

	// Test seams; nil means the real implementation.
	guard     dnsguard.Guard
	tun       TUNLayer
	resolvers func(ctx context.Context, exclude string) ([]netip.Addr, error)
	domains   func(ctx context.Context, exclude string) ([]string, error)
	// lookup resolves a server name: through server when it is valid,
	// else through the system resolver.
	lookup       func(ctx context.Context, host string, server netip.AddrPort) (netip.Addr, error)
	fetchRuleSet func(ctx context.Context, url string, proxy *url.URL) ([]byte, error)
	// fetchGeo stands in for downloads from the sources of the user's rules.
	fetchGeo func(ctx context.Context, url string, proxy *url.URL, limit int64) ([]byte, error)
	// ruleSetBaseline stands in for the built-in rule sets (ruleset.Baseline).
	ruleSetBaseline func(tag string) ([]byte, time.Time, bool)
	coreVersion     func(ctx context.Context, k core.Kind, bin string) (string, error)
	hostIPv6        func() bool
	ipv6Off         func() bool // the system refuses IPv6 on new interfaces
	physical        func() (ping.Bind, error)
	icmpPing        func(ctx context.Context, ip netip.Addr, b ping.Bind) (time.Duration, error)
	verboseKeep     time.Duration // verbose.go; tests shorten it
	tcpPing         func(ctx context.Context, ap netip.AddrPort, b ping.Bind) (time.Duration, error)
	// routeAdd and routeDel manage the host route that keeps the connected
	// server's own traffic out of the tunnel (serverroute.go). nil means the
	// platform default (internal/serverroute).
	routeAdd func(netip.Addr) (serverroute.Route, error)
	routeDel func(serverroute.Route) error
	// routeWant is the route routeAdd would make now (followServerRoute).
	routeWant   func(netip.Addr) (serverroute.Route, error)
	netInterval time.Duration
	netUp       func() bool
	netName     func() string
	netPoll     time.Duration // how often a connection looks whether the network is there
	netSettle   time.Duration // how long a connection that finds no network looks again before waiting
	// blockedRetry stands in for blockedRetryMin (killswitch.go).
	blockedRetry time.Duration
	netGrace     time.Duration // how long a returned network may take to carry the tunnel again
	netEvidence  time.Duration // how often a wait for the network tries the server anyway
	// keepDNSEvery stands in for keepDNSInterval.
	keepDNSEvery time.Duration
	// trafficEvery, trafficIdleEvery and trafficHiddenEvery stand in for
	// trafficInterval, trafficIdleInterval and trafficHiddenInterval.
	trafficEvery       time.Duration
	trafficIdleEvery   time.Duration
	trafficHiddenEvery time.Duration
	speedURL           string        // instead of speedServer
	speedSources       []speedSource // instead of nodeSpeedSources
	ookla              func(proxy *url.URL) ooklaTest
	// leakBase and leakDomain stand in for bash.ws; leakHome for looking
	// up the address outside the VPN; leakGeo for the second geolocation
	// services of the exit address.
	leakBase   string
	leakDomain string
	leakHome   func(ctx context.Context) (IPInfo, error)
	leakGeo    []exitGeoSource

	// dnsProbe tries a DNS server (dnscheck.go); dnsRecheck stands in for
	// directDNSRecheck.
	dnsProbe   func(ctx context.Context, raw string, tunnel bool) (res dnsprobe.Result, skip string)
	dnsRecheck time.Duration

	// dohLookup looks a server name up over DNS over HTTPS, leaving as b
	// says, when the system's resolver fails it in a latency test.
	dohLookup func(ctx context.Context, host string, b ping.Bind) ([]netip.Addr, error)

	checkRelease     func(ctx context.Context, client *http.Client, src selfupdate.Source) (selfupdate.Release, error)
	downloadRelease  func(ctx context.Context, client *http.Client, rel selfupdate.Release, dir string) (string, error)
	launchInstaller  func(path, logPath string) error
	appSessions      func() []uint32
	startApp         func(sessions []uint32) error
	updateFirstCheck time.Duration
	updateTick       time.Duration
	// dialDirect makes the direct connections of viaProxyOrDirect and
	// viaDirectOrProxy; retryDelay stands in for retryAfterConnectDelay.
	dialDirect func(ctx context.Context, network, addr string) (net.Conn, error)
	retryDelay time.Duration
	// coreApplyEvery, coreApplyQuiet and coreApplyRate stand in for the
	// constants of the same names (coreapply.go).
	coreApplyEvery time.Duration
	coreApplyQuiet time.Duration
	coreApplyRate  int64
}

// DefaultDataDir is where the daemon keeps its state.
func DefaultDataDir() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("ProgramData"), "CoreShift")
	}
	return "/var/lib/coreshift"
}

// DefaultDNS is used when the caller has no preference.
var DefaultDNS = DNSSettings{
	Remote: "https://1.1.1.1/dns-query",
	FakeIP: true,
	Strict: true,
}

// alwaysDirect are local names that never make sense through the tunnel.
var alwaysDirect = []string{"lan", "local", "home.arpa"}

// OptionsFromSettings converts the stored settings.
func OptionsFromSettings(set store.Settings) Options {
	c := set.Cores
	o := Options{
		Priority: slices.Clone(c.Priority),
		Mode:     supervisor.Auto,
		Health: supervisor.Health{
			URL:        c.HealthURL,
			Interval:   time.Duration(c.HealthIntervalS) * time.Second,
			Failures:   c.HealthFailures,
			MaxLatency: time.Duration(c.MaxLatencyMS) * time.Millisecond,
		},
		ReturnToPrimaryAfter: time.Duration(c.ReturnAfterMin) * time.Minute,
		LatencyTest:          c.LatencyTest,
		Fragment:             c.Fragment,
		Verbose:              set.Log.Verbose,
		SwitchServer:         c.SwitchServer,
		NoBatterySaving:      !set.BatterySaving,
		KillSwitch:           set.KillSwitch,
		TUN:                  set.TUN,
		IPv6:                 set.IPv6,
		DirectApps:           slices.Clone(set.Routing.DirectApps),
		DirectIPs:            prefixes(set.Routing.DirectIPs),
		ProxyDomains:         slices.Clone(set.Routing.ProxyDomains),
		ProxyIPs:             prefixes(set.Routing.ProxyIPs),
		ProxyApps:            slices.Clone(set.Routing.ProxyApps),
		Selective:            set.Routing.Mode == store.RouteSelected,
		BlockDomains:         slices.Clone(set.Routing.BlockDomains),
		AppFilter:            set.Routing.AppFilter,
		FilterApps:           slices.Clone(set.Routing.FilterApps),
		Rules:                slices.Clone(set.Routing.Rules),
		Geo:                  set.Routing.Geo,
		BlockAds:             set.Routing.BlockAds,
		SystemProxy:          set.Proxy.System,
		ProxyAuth:            core.SOCKSAuth{User: set.Proxy.User, Pass: set.Proxy.Pass},
		ProxyOpenHTTP:        set.Proxy.OpenHTTP,
		DNS: DNSSettings{
			Remote:          set.DNS.Remote,
			Direct:          set.DNS.Direct,
			FakeIP:          set.DNS.FakeIP,
			DirectSuffixes:  slices.Clone(set.Routing.DirectDomains),
			RussiaDirect:    set.Routing.RussiaDirect,
			RussiaAbroad:    set.Routing.RussiaAbroad,
			BlockBrowserDoH: set.DNS.BlockBrowserDoH,
			BlockDoT:        set.DNS.BlockDoT,
			Strict:          set.DNS.Strict,
		},
	}
	if c.Mode == store.ModeManual {
		o.Mode, o.ManualCore = supervisor.Manual, c.Manual
	}
	return o
}

// prefixes parses the store's address lists, which it has validated.
func prefixes(list []string) []netip.Prefix {
	var out []netip.Prefix
	for _, v := range list {
		if p, err := netip.ParsePrefix(v); err == nil {
			out = append(out, p)
		} else if a, err := netip.ParseAddr(v); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return out
}

func (o Options) withDefaults() Options {
	if o.DNS.Remote == "" {
		// No DNS preferences: the defaults, keeping what the caller did set.
		d := DefaultDNS
		d.Direct, d.DirectSuffixes, d.RussiaDirect, d.RussiaAbroad = o.DNS.Direct, o.DNS.DirectSuffixes, o.DNS.RussiaDirect, o.DNS.RussiaAbroad
		d.BlockBrowserDoH, d.BlockDoT = o.DNS.BlockBrowserDoH, o.DNS.BlockDoT
		o.DNS = d
	}
	if len(o.Priority) == 0 {
		for _, a := range core.Adapters() {
			o.Priority = append(o.Priority, a.Kind())
		}
	}
	return o
}

func (o Options) policy() supervisor.Policy {
	return supervisor.Policy{
		Priority: o.Priority, Mode: o.Mode, ManualCore: o.ManualCore,
		Health: o.Health, ReturnToPrimaryAfter: o.ReturnToPrimaryAfter, Fragment: o.Fragment,
		LogLevel: o.logLevel(),
	}
}

// logLevel is the cores' log level: info for a verbose journal, else
// the default.
func (o Options) logLevel() string {
	if o.Verbose {
		return "info"
	}
	return ""
}
