//go:build android

// Package mobile runs the CoreShift engine inside the Android app. It is
// bound with gomobile (packaging/android/build.ps1); the app implements
// Platform in Kotlin.
//
// The engine is the desktop service, unchanged: the same store, supervisor
// and auto-swap, and the same HTTP API on 127.0.0.1, which the Flutter UI
// reads through dataDir/api.json just as on the desktop. What differs is
// the TUN + DNS layer: sing-box runs inside the app on the TUN of Android's
// VpnService, and the VPN leaves the app itself out, so the cores, which
// the app starts as programs, reach their servers directly.
package mobile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/ping"
	"coreshift/engine/internal/service"
	"coreshift/engine/internal/store"
	"coreshift/engine/internal/subscription"

	// Needed by the code gomobile generates.
	_ "golang.org/x/mobile/bind"
)

// Platform is implemented by the app.
type Platform interface {
	// OpenTun starts the VpnService with cfg and returns its TUN's file
	// descriptor, which the VpnService keeps owning.
	OpenTun(cfg *TunConfig) (int32, error)
	// CloseTun stops the VpnService.
	CloseTun()
	// InstallUpdate hands the verified APK at path to Android's installer,
	// which asks the user to update the app.
	InstallUpdate(path string) error
	// StateChanged reports the connection for the notification and the
	// quick settings tile: the state ("idle", "connecting", "connected",
	// "disconnecting", "failed", "blocked" (the kill switch holds the TUN
	// with traffic refused), or "no-network": waiting for a network to
	// connect, or with the VPN held until it returns), the server, when
	// it connected (Unix milliseconds, 0 when not connected) and whether
	// the connection is the proxy without the VPN ("Прокси без VPN"),
	// which the app keeps alive in a foreground service of its own, no
	// VpnService built.
	StateChanged(state, node string, sinceMillis int64, proxyOnly bool)
	// Traffic reports the speed while connected and the screen is on, in
	// bytes per second: every second, every other in battery saver.
	Traffic(downRate, upRate int64)
	// Notify shows a notification about a subscription running out; a
	// tap opens CoreShift. One notification per title.
	Notify(title, body string)
	// ConnectionAllowed reports whether a connection the TUN got, from
	// source to destination (protocol 6 TCP, 17 UDP), is of an app the
	// VPN is for. An app left out of the per-app VPN can still bind its
	// socket to the TUN's interface; asked while an app filter is on.
	ConnectionAllowed(protocol int32, source string, sourcePort int32, destination string, destinationPort int32) bool
}

// watchSubscriptions tells Android of subscriptions running out, whether
// or not the app is open: soon after the start and every hour, as long as
// the engine runs (the VPN keeps it running). Each step once.
func watchSubscriptions(ctx context.Context, st *store.Store, dataDir string, p Platform) {
	alerts := subAlerts{path: filepath.Join(dataDir, "sub_warned.json")}
	check := func() {
		lang := uiLang(dataDir)
		for _, w := range alerts.due(st.Subscriptions(), time.Now()) {
			p.Notify(w.title.In(lang), w.body.In(lang))
		}
	}
	// A moment for the subscriptions due a refresh to get it first.
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			check()
			t.Reset(time.Hour)
		}
	}
}

// Status is the connection as the notification and the tile show it.
type Status struct {
	State       string
	Node        string
	SinceMillis int64
	// ProxyOnly: the connection is the proxy without the VPN.
	ProxyOnly bool
}

func statusOf(svc *service.Service) *Status {
	st := svc.Status()
	var since int64
	if !st.Since.IsZero() {
		since = st.Since.UnixMilli()
	}
	return &Status{State: string(st.State), Node: st.Node, SinceMillis: since, ProxyOnly: !st.TUN}
}

// CurrentStatus returns the connection now; idle before the engine runs.
func CurrentStatus() *Status {
	mu.Lock()
	e := running
	mu.Unlock()
	if e == nil {
		return &Status{State: string(service.Idle)}
	}
	return statusOf(e.svc)
}

// actionFrom says, for the journal, where an action without the UI came
// from: "tile" (the quick settings tile) or "notification".
func actionFrom(what msg.Msg, from string) msg.Msg {
	switch from {
	case "tile":
		return msg.New("action.from_tile", "what", what)
	case "notification":
		return msg.New("action.from_notification", "what", what)
	}
	return what
}

// Connect connects the selected server without the UI, from the quick
// settings tile (from "tile", see actionFrom). It blocks until connected or
// failed.
func Connect(from string) error {
	mu.Lock()
	e := running
	mu.Unlock()
	if e == nil {
		return errors.New("the engine is not running")
	}
	if name, ok := e.svc.SelectedName(); ok {
		what := msg.New("action.connect")
		if name != "" {
			what = msg.New("action.connect_node", "name", name)
		}
		e.svc.LogActionMsg("", actionFrom(what, from))
	}
	return e.svc.ConnectSelected(e.ctx)
}

// report passes state changes and the speed to the app until ctx ends.
func report(ctx context.Context, svc *service.Service, p Platform) {
	events, unsubscribe := svc.Subscribe(false)
	defer unsubscribe()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-events:
			switch e.Kind {
			case "state":
				st := statusOf(svc)
				p.StateChanged(st.State, st.Node, st.SinceMillis, st.ProxyOnly)
			case "traffic":
				// With the screen off no one sees the notification's speed;
				// the first sample after it comes on brings it up to date.
				if !svc.Background() {
					p.Traffic(e.DownRate, e.UpRate)
				}
			}
		}
	}
}

// TunConfig is what the VpnService is built with.
type TunConfig struct {
	Address4 string // "172.19.0.1/30"
	Address6 string // empty when IPv6 is off
	DNS      string // the tunnel's resolver, "172.19.0.2"
	MTU      int32
	// AllowedApps, when set, are the only apps in the VPN; otherwise
	// DisallowedApps stay out of it. Package names, one per line.
	AllowedApps    string
	DisallowedApps string
	// ExcludeRoutes are subnets kept out of the VPN, one per line
	// ("192.168.0.0/16"): the local network, which then takes the
	// device's own routes. Android 13 and later apply them.
	ExcludeRoutes string
}

// coreFiles are the cores as the APK ships them: Android lets apps run
// programs only from their native library directory, as lib*.so files.
var coreFiles = map[core.Kind]string{
	core.Xray:    "libxray.so",
	core.SingBox: "libsingbox.so",
	core.Mihomo:  "libmihomo.so",
}

type engine struct {
	ctx     context.Context
	cancel  context.CancelFunc
	svc     *service.Service
	srv     *http.Server
	apiFile string
}

var (
	mu      sync.Mutex
	running *engine
)

// Start runs the engine: settings and subscriptions live in dataDir, the
// cores come from libDir (the app's native library directory). It writes
// dataDir/api.json, the address and token of the API. deviceID (the
// ANDROID_ID), osVersion and model identify the phone to subscription
// panels that limit devices. Starting a running engine does nothing.
func Start(dataDir, libDir, deviceID, osVersion, model string, p Platform) error {
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		return nil
	}
	subscription.SetDeviceInfo(deviceID, osVersion, model)

	bins := map[core.Kind]string{}
	for k, name := range coreFiles {
		path := filepath.Join(libDir, name)
		if _, err := os.Stat(path); err == nil {
			bins[k] = path
		}
	}
	st, err := service.OpenStore(dataDir, store.Options{})
	if err != nil && !errors.Is(err, store.ErrReset) {
		return err
	}
	tun := &vpnTUN{platform: p, dir: filepath.Join(dataDir, "tun")}
	svc, err := service.New(service.Config{
		DataDir:         dataDir,
		Binaries:        bins,
		Store:           st,
		TUNLayer:        tun,
		SystemResolvers: currentNetwork.resolvers,
		SearchDomains:   currentNetwork.searchDomains,
		// The app is outside the VPN: pings and lookups of servers leave
		// by the default network.
		PhysicalBind:  func() (ping.Bind, error) { return ping.Bind{}, nil },
		AppOutsideVPN: true,
		HostIPv6:      currentNetwork.hasIPv6,
		NetworkUp:     currentNetwork.up,
		NetworkName:   currentNetwork.name,
		// Release builds for phones look for new APKs; the user installs
		// them. The emulator's (x86_64) has none to take.
		SelfUpdate:    service.Version != "dev" && (runtime.GOARCH == "arm64" || runtime.GOARCH == "arm"),
		SelfUpdateOff: "only the phones' APKs (ARM) update themselves",
		InstallUpdate: p.InstallUpdate,
		// The app is often open for a moment only.
		FirstUpdateCheck: 20 * time.Second,
		// The DNS leak test asks the tunnel the way apps do.
		TUNLookup: tunLookup,
		// The VPN's notification shows the speed, the app open or not.
		NotificationSpeed: true,
	})
	if err != nil {
		return err
	}
	tun.log = svc.Log
	currentNetwork.onChange(svc.NetworkChanged)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := netip.MustParseAddrPort(ln.Addr().String())
	var raw [32]byte
	rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	info, _ := json.Marshal(map[string]string{"address": "http://" + addr.String(), "token": token})
	apiFile := filepath.Join(dataDir, "api.json")
	if err := os.WriteFile(apiFile, info, 0o600); err != nil {
		ln.Close()
		return fmt.Errorf("write %s: %w", apiFile, err)
	}
	srv := service.NewAPIServer(service.NewAPI(svc, token, addr))
	go srv.Serve(ln)

	ctx, cancel := context.WithCancel(context.Background())
	go svc.WarmUp(ctx)
	go st.RunUpdater(ctx, time.Minute)
	go svc.RunAppUpdates(ctx)
	go report(ctx, svc, p)
	go watchSubscriptions(ctx, st, dataDir, p)
	running = &engine{ctx: ctx, cancel: cancel, svc: svc, srv: srv, apiFile: apiFile}
	return nil
}

// Stop disconnects and stops the engine.
func Stop() {
	mu.Lock()
	e := running
	running = nil
	mu.Unlock()
	if e == nil {
		return
	}
	e.svc.Disconnect()
	e.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if e.srv.Shutdown(ctx) != nil {
		e.srv.Close() // event streams never go idle
	}
	os.Remove(e.apiFile)
}

// ProxyOnly reports whether the settings choose the proxy without the VPN
// ("Все приложения через VPN" off): connecting then needs no VPN
// permission, and the app keeps the engine alive with a foreground
// service of its own.
func ProxyOnly() bool {
	mu.Lock()
	e := running
	mu.Unlock()
	return e != nil && !e.svc.Options().TUN
}

// AutoConnectEnabled reports whether the settings ask to connect on start
// ("Автозапуск"): when CoreShift opens and when the phone starts.
func AutoConnectEnabled() bool {
	mu.Lock()
	e := running
	mu.Unlock()
	return e != nil && e.svc.AutoConnectEnabled()
}

// AutoConnect connects the selected node when the settings ask for it and
// nothing is connected yet, retrying while the network comes up. It blocks
// and reports whether the VPN is up at the end.
func AutoConnect() bool {
	mu.Lock()
	e := running
	mu.Unlock()
	if e == nil {
		return false
	}
	e.svc.AutoConnect(e.ctx)
	return e.svc.Status().State == service.Connected
}

// Disconnect turns the VPN off without the UI, from the notification or
// the quick settings tile (from "notification" or "tile", see actionFrom).
func Disconnect(from string) {
	mu.Lock()
	e := running
	mu.Unlock()
	if e != nil {
		if e.svc.Status().State != service.Idle {
			e.svc.LogActionMsg("", actionFrom(msg.New("action.disconnect"), from))
		}
		e.svc.Disconnect()
	}
}

// SetScreenOn tells the engine whether the phone's screen is on. With it
// off the engine wakes the phone less: the traffic is sampled every half
// minute, a working connection is checked once a minute, and the
// notification's speed is left alone (service.SetBackground, power.go).
// The app calls it at start and on every change.
func SetScreenOn(on bool) {
	mu.Lock()
	e := running
	mu.Unlock()
	if e != nil {
		e.svc.SetBackground(!on)
	}
}

// SetPowerSave tells the engine whether the phone saves its battery:
// Android's battery saver is on, or the phone dozes. The engine then does
// less still: with the screen on the notification's speed moves every
// other second and a working connection is checked at most every half
// minute; with it off, every five minutes (service.SetPowerSave). The app
// calls it at start and on every change.
func SetPowerSave(on bool) {
	mu.Lock()
	e := running
	mu.Unlock()
	if e != nil {
		e.svc.SetPowerSave(on)
	}
}

// Revoked tells the engine that Android took the VPN away: the user
// started another VPN app or turned CoreShift off in the system settings.
func Revoked() {
	currentTUN.revoke()
}

// langCache keeps AppLanguage's answer a few seconds: the notification with
// the speed asks it every second.
var langCache struct {
	sync.Mutex
	lang string
	at   time.Time
}

// AppLanguage is the language the app last showed, "ru" or "en": the VPN's
// notification and the quick settings tile speak it too. "ru" before the
// engine starts.
func AppLanguage() string {
	mu.Lock()
	e := running
	mu.Unlock()
	if e == nil {
		return "ru"
	}
	langCache.Lock()
	defer langCache.Unlock()
	if langCache.lang == "" || time.Since(langCache.at) > 5*time.Second {
		langCache.lang, langCache.at = uiLang(filepath.Dir(e.apiFile)), time.Now()
	}
	return langCache.lang
}
