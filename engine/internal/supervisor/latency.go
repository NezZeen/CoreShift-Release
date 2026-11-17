package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/node"
	"coreshift/engine/internal/proc"
)

// LatencyResult is the outcome of testing one node.
type LatencyResult struct {
	// Index is the node's position in the tested slice.
	Index   int
	Core    core.Kind
	Latency time.Duration
	Err     error
}

// latencyTimeout bounds the request through a test core; starting the core
// has its own limit (StartTimeout). Tests shorten it.
var latencyTimeout = 5 * time.Second

// TestLatency measures each node the way the health check does: it starts
// the node's first core on a free port, fetches the health URL through it
// and stops it. When that core fails, the node's next cores are tried in
// turn, as a real connection would swap to them, and the result names the
// core that worked; but not when the core ran and the server never
// answered through it: another core would wait as long for the same
// silence, and a list with many dead servers took many minutes. The result is the real delay through the proxy, and a
// node no core can use shows up as an error. Up to concurrency nodes are tested
// at once, independently of any running connection. serverAddrs, if not
// nil, holds each node's resolved server address (see core.Options.
// ServerAddr); without one the core resolves the name itself, which some
// cores do slowly. onResult is called for each node as it finishes, from
// several goroutines.
func (s *Supervisor) TestLatency(ctx context.Context, nodes []node.Node, serverAddrs []string, concurrency int, onResult func(LatencyResult)) {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()
	if concurrency < 1 {
		concurrency = 1
	}
	// A goroutine per test running, not per node: a subscription may list
	// thousands.
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i := range nodes {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			onResult(LatencyResult{Index: i, Err: ctx.Err()})
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			var addr string
			if i < len(serverAddrs) {
				addr = serverAddrs[i]
			}
			r := s.testNode(ctx, cfg, &nodes[i], addr)
			r.Index = i
			onResult(r)
		}()
	}
	wg.Wait()
}

func (s *Supervisor) testNode(ctx context.Context, cfg Config, n *node.Node, serverAddr string) LatencyResult {
	chain, err := cfg.chain(n)
	if err != nil {
		return LatencyResult{Err: err}
	}
	var errs []error
	for _, k := range chain {
		lat, silent, err := s.testCore(ctx, cfg, k, n, serverAddr)
		if err == nil {
			return LatencyResult{Core: k, Latency: lat}
		}
		errs = append(errs, fmt.Errorf("%s: %w", k, err))
		if ctx.Err() != nil || silent {
			return LatencyResult{Core: k, Err: errors.Join(errs...)}
		}
	}
	return LatencyResult{Core: chain[0], Err: errors.Join(errs...)}
}

// testCore measures n through one core. A failure carries the core's last
// log line, which usually says why. silent means the core ran and the
// requests through it waited out their time without an answer: the server,
// not the core, is the likely trouble. A core that fails at once (an error
// of the protocol, a refusal) is not silent: another core may do better.
func (s *Supervisor) testCore(ctx context.Context, cfg Config, k core.Kind, n *node.Node, serverAddr string) (lat time.Duration, silent bool, err error) {
	tc, err := s.startTestCore(ctx, cfg, k, n, serverAddr)
	if err != nil {
		return 0, false, err
	}
	proxy := tc.inbound().URL()
	began := time.Now()
	lat, err = delayThrough(ctx, proxy, cfg.Health.URL, latencyTimeout)
	// The health URL may be out of reach where others are not.
	if err != nil && ctx.Err() == nil {
		lat, err = checkHealth(ctx, proxy, Health{URL: cfg.Health.URL, Timeout: latencyTimeout})
	}
	tc.stop()
	if err != nil {
		return 0, time.Since(began) >= latencyTimeout*3/2, tc.explain(err)
	}
	return max(lat, time.Microsecond), false, nil // the clock may not tick on loopback
}

// testCoreProc is a core started for a test, on a free loopback port.
type testCoreProc struct {
	p      *proc.Process
	dir    string
	listen netip.AddrPort
	key    core.Key
	last   *lastLine
}

// inbound is the test core's inbound, with its key.
func (tc *testCoreProc) inbound() core.Inbound { return core.Inbound{Addr: tc.listen, Key: tc.key} }

// startTestCore starts k for n on a free loopback port and waits until its
// SOCKS port answers. The caller stops it with stop; a core that fails to
// start is stopped here, and the error carries its last log line.
func (s *Supervisor) startTestCore(ctx context.Context, cfg Config, k core.Kind, n *node.Node, serverAddr string) (*testCoreProc, error) {
	a, _ := core.ByKind(k)
	listen, err := freeLoopbackPort()
	if err != nil {
		return nil, err
	}
	base := filepath.Join(cfg.WorkDir, "latency")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(base, string(k)+"-")
	if err != nil {
		return nil, err
	}
	key := core.NewKey()
	conf, err := a.Render(n, core.Options{Listen: listen, Key: key, LogLevel: cfg.LogLevel, ServerAddr: serverAddr, Fragment: cfg.Fragment,
		Version: s.coreVersion(ctx, cfg, k)})
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	path := filepath.Join(dir, a.ConfigName())
	if err := os.WriteFile(path, conf, 0o600); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	tc := &testCoreProc{dir: dir, listen: listen, key: key, last: &lastLine{}}
	tc.p, err = s.group.Start(proc.Spec{Name: string(k), Path: cfg.Binaries[k], Args: a.RunArgs(path, dir), Dir: dir, OnLine: tc.last.set})
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	err = tc.p.WaitFor(ctx, cfg.StartTimeout, "socks port", func() bool { return proc.PortOpen(listen) })
	if err == nil && !coreListens(tc.p, listen) {
		err = errPortTaken(listen)
	}
	if err != nil {
		tc.stop()
		return nil, tc.explain(err)
	}
	return tc, nil
}

// stop ends the core and removes its files.
func (tc *testCoreProc) stop() {
	tc.p.Stop()
	os.RemoveAll(tc.dir)
}

// explain adds the core's last log line to err, if it logged one.
func (tc *testCoreProc) explain(err error) error {
	if l := tc.last.get(); l != "" {
		return fmt.Errorf("%w; core log: %s", err, l)
	}
	return err
}

// WithNodeProxy starts a test core for n, the first of its chain that
// starts, and calls fn with the core's inbound as a proxy (core.Inbound.URL,
// key included: never print it; core.SetProxy uses it). The core stops when fn returns. A core that fails to
// start gives way to the next of the chain, as in a latency test; an error
// of fn is the result, for a request through the proxy that fails is the
// server's trouble, not the core's. serverAddr is as in TestLatency. It
// returns the core that ran fn.
func (s *Supervisor) WithNodeProxy(ctx context.Context, n *node.Node, serverAddr string, fn func(ctx context.Context, proxy *url.URL) error) (core.Kind, error) {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()
	chain, err := cfg.chain(n)
	if err != nil {
		return "", err
	}
	var errs []error
	for _, k := range chain {
		tc, err := s.startTestCore(ctx, cfg, k, n, serverAddr)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", k, err))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		err = fn(ctx, tc.inbound().URL())
		tc.stop()
		if err != nil {
			err = tc.explain(err)
		}
		return k, err
	}
	return chain[0], errors.Join(errs...)
}

// lastLine keeps the last line a test core logged. Cores run at warning
// level, so that line is normally the error behind a failed request.
type lastLine struct {
	mu   sync.Mutex
	line string
}

func (l *lastLine) set(line string) {
	line = strings.TrimSpace(proc.StripANSI(line))
	if line == "" {
		return
	}
	if len(line) > 300 {
		line = line[:300] + "…"
	}
	l.mu.Lock()
	l.line = line
	l.mu.Unlock()
}

func (l *lastLine) get() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.line
}

// freeLoopbackPort asks the system for a loopback port nobody uses right now.
func freeLoopbackPort() (netip.AddrPort, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("find a free port: %w", err)
	}
	defer ln.Close()
	return netip.ParseAddrPort(ln.Addr().String())
}
