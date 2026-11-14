package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	stdlog "log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/redact"
	"coreshift/engine/internal/service"
	"coreshift/engine/internal/store"
	"coreshift/engine/internal/subscription"
)

// runVPN brings the full VPN (TUN + DNS guard + cores) up in the foreground
// until Ctrl+C. It is the quickest way to try the whole engine without the UI.
func runVPN(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("vpn", flag.ExitOnError)
	ef := addEngineFlags(fs)
	pick := fs.String("node", "", "use the first node whose name contains this (default: first node)")
	ua := fs.String("ua", subscription.DefaultUserAgent, "User-Agent sent when the file holds a subscription URL")
	verbose := fs.Bool("v", false, "print core output and every health check")
	fs.Parse(args)
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: coreshiftd vpn [flags] <file with a link, a subscription or its URL | ->")
		os.Exit(2)
	}
	if !isElevated() {
		return errors.New("creating the TUN interface and changing system DNS need administrator rights; run from an elevated console")
	}

	n, err := readNode(ctx, fs.Arg(0), *pick, *ua)
	if err != nil {
		return err
	}
	cfg, err := ef.config(true)
	if err != nil {
		return err
	}
	svc, err := service.New(cfg)
	if err != nil {
		return err
	}
	if err := svc.Recover(ctx); err != nil {
		fmt.Println("warning: restoring DNS left by a previous run:", err)
	}
	events, unsubscribe := svc.Subscribe(false)
	defer unsubscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for e := range events {
			printServiceEvent(os.Stdout, e, *verbose)
		}
	}()

	fmt.Printf("node: %s (%s)   chain: %v\n", n.Name, n.Protocol, svc.Compatible(&n))
	if err := svc.Connect(ctx, n); err != nil {
		return err
	}
	fmt.Printf("\nVPN is up: all traffic goes through %q. Ctrl+C to disconnect.\n\n", n.Name)
	<-ctx.Done()
	fmt.Println("\ndisconnecting...")
	svc.Disconnect()
	time.Sleep(200 * time.Millisecond) // let the last events print
	return nil
}

// runServe runs the daemon in the foreground: the service plus its HTTP API.
// Settings and subscriptions come from the store in the data directory.
func runServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	df := addDaemonFlags(fs)
	apiAddr := fs.String("api", defaultAPIAddr, apiAddrUsage)
	verbose := fs.Bool("v", false, "print core output and every health check")
	withApp := fs.Bool("exit-without-app", false, "stop, disconnecting, once the app is closed")
	fs.Parse(args)
	cfg, err := df.config()
	if err != nil {
		return err
	}
	return serve(ctx, cfg, *apiAddr, os.Stdout, *verbose, *withApp)
}

// The API listens on a loopback port the system picks at each start, which
// nobody can take beforehand; api.json says which.
const (
	defaultAPIAddr = "127.0.0.1:0"
	apiAddrUsage   = "loopback address of the UI API (port 0: any free port)"
)

// apiInfo is written to <data dir>/api.json for the UI to find the daemon.
type apiInfo struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}

// Grace periods of -exit-without-app: how long the app may take to connect
// after the daemon starts, and to come back after its event stream ends.
const (
	appFirstWait = time.Minute
	appGrace     = 10 * time.Second
)

// serve runs the daemon until ctx ends or, with withApp, until the app has
// been closed for appGrace.
func serve(ctx context.Context, cfg service.Config, apiAddr string, log io.Writer, verbose, withApp bool) error {
	return serveWith(ctx, cfg, apiAddr, log, serveOptions{verbose: verbose, exitWithoutApp: withApp})
}

type serveOptions struct {
	// verbose prints core output and every health check.
	verbose bool
	// exitWithoutApp stops the daemon once the app has been closed for
	// appGrace (the Windows service, which the app starts).
	exitWithoutApp bool
	// connectWithApp runs auto-connect each time the app starts rather
	// than when the daemon does (the Linux service, which runs from boot,
	// so that "Автозапуск" connects at sign-in as on Windows). The VPN
	// stays up when the app is closed, until the user turns it off.
	connectWithApp bool
	// resumeFile, when set, carries a connection across a restart of the
	// service (resume.go).
	resumeFile string
}

func serveWith(ctx context.Context, cfg service.Config, apiAddr string, log io.Writer, o serveOptions) error {
	verbose, withApp := o.verbose, o.exitWithoutApp
	// What the engine's packages report through the standard logger (a
	// recovered parser panic, say) belongs in the service log too.
	stdlog.SetOutput(log)
	addr, err := parseAddrPort(apiAddr)
	if err != nil || !addr.Addr().IsLoopback() {
		return fmt.Errorf("-api must be a loopback address, got %q", apiAddr)
	}
	// The file of a run that crashed names a port someone else may hold
	// by now: gone before anything else, so the app never trusts it while
	// this run starts. (The app also checks that whoever answers knows the
	// token: service.APIProof.)
	infoPath := filepath.Join(cfg.DataDir, "api.json")
	if err := os.Remove(infoPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(log, "warning: remove the API file of an earlier run:", err)
	}
	if !isElevated() {
		// Codes, not sentences: the app words them in its language
		// (engine/internal/msg), with the Russian text going along.
		cfg.TUNUnavailable = "tun.unavailable.no_admin"
		if runtime.GOOS == "linux" {
			cfg.TUNUnavailable = "tun.unavailable.no_root"
		}
	}
	st, err := service.OpenStore(cfg.DataDir, store.Options{})
	if errors.Is(err, store.ErrReset) {
		fmt.Fprintln(log, "warning:", err)
	} else if err != nil {
		return err
	}
	cfg.Store = st
	svc, err := service.New(cfg)
	if err != nil {
		return err
	}
	if err := svc.Recover(ctx); err != nil {
		fmt.Fprintln(log, "warning: restoring DNS left by a previous run:", err)
	}
	events, unsubscribe := svc.Subscribe(false)
	defer unsubscribe()
	go func() {
		for e := range events {
			printServiceEvent(log, e, verbose || svc.LogVerbose(), svc.ServerHost())
		}
	}()

	ln, bound, token, err := openAPI(addr, infoPath)
	if err != nil {
		return err
	}
	defer os.Remove(infoPath)
	// Windows: members added to the API group later may read it too.
	go service.KeepShared(ctx, infoPath)

	srv := service.NewAPIServer(service.NewAPI(svc, token, bound))
	go srv.Serve(ln)
	set := st.Settings()
	fmt.Fprintf(log, "API listening on %s (token in %s); %d subscriptions, TUN %v\n",
		bound, infoPath, len(st.Subscriptions()), set.TUN && cfg.TUNUnavailable == "")

	if withApp {
		var stop context.CancelFunc
		ctx, stop = context.WithCancel(ctx)
		defer stop()
		go func() {
			if svc.WaitAppGone(ctx, appFirstWait, appGrace) {
				fmt.Fprintln(log, "the app is closed")
				stop()
			}
		}()
	}
	go svc.WarmUp(ctx)
	go st.RunUpdater(ctx, time.Minute)
	go svc.RunAppUpdates(ctx)
	if o.resumeFile != "" && takeResume(o.resumeFile, bootID(), time.Now()) {
		fmt.Fprintln(log, "the VPN was on when the service stopped: connecting again")
		go func() {
			if err := svc.Resume(ctx); err != nil && ctx.Err() == nil {
				fmt.Fprintln(log, "resume:", err)
			}
		}()
	}
	if o.connectWithApp {
		go autoConnectWithApp(ctx, svc, log)
	} else {
		go func() {
			if err := svc.AutoConnect(ctx); err != nil && ctx.Err() == nil {
				fmt.Fprintln(log, "auto-connect:", err)
			}
		}()
	}

	<-ctx.Done()
	fmt.Fprintln(log, "shutting down")
	if o.resumeFile != "" && svc.Status().State == service.Connected {
		if err := writeResume(o.resumeFile, bootID()); err != nil {
			fmt.Fprintln(log, "warning: remember the connection for the restart:", err)
		}
	}
	svc.Disconnect()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if srv.Shutdown(shutdownCtx) != nil {
		srv.Close() // event streams never go idle
	}
	return nil
}

// openAPI listens on addr and publishes the address it got and a new token
// in infoPath, for the app. With port 0 the system picks a free port:
// nobody can take it beforehand, and only infoPath says which it is.
func openAPI(addr netip.AddrPort, infoPath string) (net.Listener, netip.AddrPort, string, error) {
	ln, err := net.Listen("tcp", addr.String())
	if err != nil {
		return nil, netip.AddrPort{}, "", err
	}
	bound, err := netip.ParseAddrPort(ln.Addr().String())
	if err != nil {
		ln.Close()
		return nil, netip.AddrPort{}, "", err
	}
	var raw [32]byte
	rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	info, _ := json.MarshalIndent(apiInfo{Address: "http://" + bound.String(), Token: token}, "", "  ")
	if err := service.WriteShared(infoPath, info); err != nil {
		ln.Close()
		return nil, netip.AddrPort{}, "", fmt.Errorf("write %s: %w", infoPath, err)
	}
	return ln, bound, token, nil
}

func parseAddrPort(s string) (netip.AddrPort, error) { return netip.ParseAddrPort(s) }

// logStamp is when a line of the service's log happened: the date and the
// zone too, since the service runs for weeks and support is elsewhere.
const logStamp = "2006-01-02T15:04:05-07:00"

// printServiceEvent writes e as a line of the service's log. The cores'
// and the TUN layer's output goes there whole only with verbose (the
// user's «Подробно», or -v): it names every site opened. Without it only
// their warnings and errors go, with the sites' names hidden but those in
// keep (the server's). What CoreShift says itself is in English there
// when the engine knows the words (msg.catalog_en), else in Russian.
func printServiceEvent(w io.Writer, e service.Event, verbose bool, keep ...string) {
	ts := e.Time.Format(logStamp)
	switch e.Kind {
	case "state":
		line := fmt.Sprintf("%s  STATE      %s", ts, e.State)
		if e.Error != "" {
			line += ": " + said(e, e.Error)
		}
		fmt.Fprintln(w, line)
	case "core-state":
		fmt.Fprintf(w, "%s  core       %s %s\n", ts, e.Reason, e.Core)
	case "swap":
		fmt.Fprintf(w, "%s  SWAP       %s -> %s  (%s)\n", ts, e.From, e.Core, e.Reason)
	case "core-failed":
		fmt.Fprintf(w, "%s  DROPPED    %s (%s): %s\n", ts, e.Core, e.Reason, e.Error)
	case "app-update":
		// The service's log is where a failed self-update is looked into.
		fmt.Fprintf(w, "%s  update     %s %s %s\n", ts, e.Reason, e.Line, e.Error)
	case "tun", "dns":
		if e.Error != "" {
			fmt.Fprintf(w, "%s  %-10s %s\n", ts, e.Kind, said(e, e.Error))
		} else {
			fmt.Fprintf(w, "%s  %-10s %s\n", ts, e.Kind, e.Reason)
		}
	case "health":
		if e.Error != "" {
			fmt.Fprintf(w, "%s  health     %s FAILED: %s\n", ts, e.Core, e.Error)
		} else if verbose {
			fmt.Fprintf(w, "%s  health     %s ok %dms\n", ts, e.Core, e.LatencyMS)
		}
	case "store":
		line := fmt.Sprintf("%s  store      %s %s", ts, e.Reason, e.Subscription)
		if e.Error != "" {
			line += ": " + e.Error
		}
		fmt.Fprintln(w, line)
	case "log":
		line := said(e, e.Line)
		switch {
		case verbose:
		case e.Code != "" || problemLine(line):
			// CoreShift's own words about the output (a repeat, a dead
			// DNS) and the problems.
			line = redact.Sites(line, keep...)
		default:
			return
		}
		fmt.Fprintf(w, "%s  %-9s| %s\n", ts, e.Source, line)
	}
}

// said is text, the Russian of e, in English when e has a code the engine
// knows in English.
func said(e service.Event, text string) string {
	if e.Code == "" {
		return text
	}
	if t := (msg.Msg{Code: e.Code, Args: e.Args}).In("en"); t != e.Code {
		return enPlaceholders.Replace(t)
	}
	return text
}

// enPlaceholders are the grouper's stand-ins in English, as the app says
// them (app/lib/l10n/engine_strings.dart).
var enPlaceholders = strings.NewReplacer("<имя>", "<name>", "<адрес>", "<address>", "<правило>", "<rule>")

// problemLine is a warning, an error or a crash of a core or the TUN
// layer, as tidy leaves their level: what the log keeps of them without
// «Подробно».
func problemLine(l string) bool {
	for _, p := range []string{"WARN", "ERROR", "FATAL", "PANIC", "panic:", "fatal error:"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}
