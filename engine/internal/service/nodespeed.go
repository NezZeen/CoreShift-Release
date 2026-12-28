package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/node"
	"coreshift/engine/internal/store"
)

// The speed of the servers in the list, one after another, as Throne's
// speed test does: a test core for the server, a measurement through it, the
// core stopped. One server at a time, so that they do not compete for the
// line. How it measures is the setting cores.speed_mode:
//
//   - full, download, upload: as the home page's test, against the
//     speedtest.net server nearest to the server's exit (found through the
//     server itself), over several connections, for cores.speed_seconds a
//     phase, the ramp-up left out (the library's steady rate);
//   - quick: one download from Cloudflare of cores.speed_mb or
//     cores.speed_seconds, whichever comes first. Cheap, and good for
//     comparing servers, but one connection on a long path never reaches
//     the line's speed in a few megabytes.
//
// A full or download test whose speedtest.net cannot be used for a server
// measures that server the quick way instead (Source says which).

var (
	// ErrNodeSpeedRunning means a speed test of the servers is in progress.
	ErrNodeSpeedRunning = errors.New("a server speed test is already running")
	// ErrNoNodesToTest means the request names no server that is in the list.
	ErrNoNodesToTest = errors.New("no servers to test")
)

const (
	// Bounds of the volume one server may download in a request.
	nodeSpeedMinBytes = 1 << 20
	nodeSpeedMaxBytes = 100 << 20
	// nodeSpeedMinSteady is the least time a figure is worth taking from.
	nodeSpeedMinSteady = 250 * time.Millisecond
	// nodeSpeedKeep is how long a result is kept: an old figure only
	// misleads.
	nodeSpeedKeep = 30 * 24 * time.Hour
)

// How long a server downloads; tests shorten these.
var (
	// nodeSpeedWindow is the longest a quick download goes on, from the
	// first byte, whatever cores.speed_seconds says.
	nodeSpeedWindow = 10 * time.Second
	// nodeSpeedWarm is what is left out of the figure at the start: TCP slow
	// start would make every server look slow.
	nodeSpeedWarm = 500 * time.Millisecond
	// nodeSpeedFirstByte is how long a source has to start sending.
	nodeSpeedFirstByte = 10 * time.Second
)

// speedSource is a file to download to measure a server's speed.
type speedSource struct {
	Name string
	// URL of the file. For a source that serves any size (Chunk > 0) it
	// has %d for the size asked.
	URL string
	// Chunk is the biggest piece asked at once from such a source:
	// Cloudflare turns away a download of more than about 10 MB with
	// "429 Too Many Requests" for half an hour (speedtest.go), so a bigger
	// volume comes as several pieces over one connection.
	Chunk int64
}

// nodeSpeedSources are tried in order; the next one only when the one
// before sent nothing through the server.
var nodeSpeedSources = []speedSource{
	{Name: "cloudflare", URL: speedServer + "/__down?bytes=%d", Chunk: 8 << 20},
	{Name: "cachefly", URL: "http://cachefly.cachefly.net/100mb.test"},
	{Name: "hetzner", URL: "https://speed.hetzner.de/100MB.bin"},
}

// NodeSpeed is the last speed test of one node.
type NodeSpeed struct {
	Subscription string `json:"subscription"`
	Fingerprint  string `json:"fingerprint"`
	Core         string `json:"core,omitempty"`
	// Source is the name of the file that was downloaded.
	Source string `json:"source,omitempty"`
	// Mbps is the download speed in megabits per second (10^6), zero for a
	// server that failed.
	Mbps float64 `json:"mbps,omitempty"`
	// Bytes is what the test moved through the server, both ways.
	Bytes int64 `json:"bytes,omitempty"`
	// UpMbps is the upload speed, when the test measured it.
	UpMbps float64 `json:"up_mbps,omitempty"`
	// LatencyMS is the delay to the speedtest.net server; Server and Country
	// say which it was. Empty for a quick test.
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Server    string `json:"server,omitempty"`
	Country   string `json:"country,omitempty"`
	// Error says why nothing was measured; ErrorCode and ErrorArgs say it
	// in the app's language (internal/msg).
	Error     string         `json:"error,omitempty"`
	ErrorCode string         `json:"error_code,omitempty"`
	ErrorArgs map[string]any `json:"error_args,omitempty"`
	TestedAt  time.Time      `json:"tested_at"`
}

// NodeSpeedRequest says which servers to test and how much each may download.
type NodeSpeedRequest struct {
	// Subscription limits the test to one subscription, empty for all.
	Subscription string `json:"subscription"`
	// Nodes limits it to these fingerprints, empty for every server.
	Nodes []string `json:"nodes"`
	// Bytes is the most one server downloads in a quick test; zero means
	// the setting cores.speed_mb.
	Bytes int64 `json:"bytes"`
	// Mode and Seconds stand in for cores.speed_mode and
	// cores.speed_seconds when set.
	Mode    string `json:"mode,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
}

// NodeSpeedStart is what a started test tells at once.
type NodeSpeedStart struct {
	Total int   `json:"total"`
	Bytes int64 `json:"bytes"`
	// Estimate is the traffic a quick test may use at most; zero for the
	// others, whose traffic depends on the line's speed.
	Estimate int64  `json:"estimate"`
	Mode     string `json:"mode"`
	Seconds  int    `json:"seconds"`
}

// NodeSpeedStatus is how the test of the servers stands.
type NodeSpeedStatus struct {
	Running bool `json:"running"`
	// Done of Total servers are through; Bytes were downloaded so far.
	Done  int   `json:"done"`
	Total int   `json:"total"`
	Bytes int64 `json:"bytes"`
	// BytesPerNode is the cap the running test has.
	BytesPerNode int64 `json:"bytes_per_node,omitempty"`
	// Mobile means the device is on mobile data, where a test costs money.
	Mobile bool `json:"mobile"`
}

type nodeSpeedState struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	loaded  bool
	results map[string]NodeSpeed // by subscription + "/" + fingerprint
	done    int
	total   int
	bytes   int64
	perNode int64
}

func (s *Service) nodeSpeedPath() string {
	if s.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(s.cfg.DataDir, "nodespeed.json")
}

// loadLocked reads the results of earlier runs, once. l.mu is held.
func (s *Service) loadNodeSpeedLocked() {
	l := &s.nodeSpeed
	if l.loaded {
		return
	}
	l.loaded = true
	l.results = map[string]NodeSpeed{}
	path := s.nodeSpeedPath()
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved map[string]NodeSpeed
	if json.Unmarshal(b, &saved) != nil {
		return
	}
	for k, r := range saved {
		if time.Since(r.TestedAt) < nodeSpeedKeep {
			l.results[k] = r
		}
	}
}

// saveNodeSpeedLocked writes the results down, so that the list shows
// them after the app, or on a phone the engine, restarts. l.mu is held.
func (s *Service) saveNodeSpeedLocked() {
	path := s.nodeSpeedPath()
	if path == "" {
		return
	}
	b, err := json.Marshal(s.nodeSpeed.results)
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) != nil {
		return
	}
	if os.Rename(tmp, path) != nil {
		os.Remove(tmp)
	}
}

// NodeSpeed returns the last speed test of a node, if it was tested.
func (s *Service) NodeSpeed(subID, fingerprint string) (NodeSpeed, bool) {
	l := &s.nodeSpeed
	l.mu.Lock()
	defer l.mu.Unlock()
	s.loadNodeSpeedLocked()
	r, ok := l.results[subID+"/"+fingerprint]
	return r, ok
}

// stopNodeSpeed ends a running speed test of the servers, keeping the
// results so far: connecting should not wait for it, and its downloads
// would compete with the connection's.
func (s *Service) stopNodeSpeed() {
	l := &s.nodeSpeed
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
}

// NodeSpeedStatus tells how the test of the servers stands.
func (s *Service) NodeSpeedStatus() NodeSpeedStatus {
	l := &s.nodeSpeed
	l.mu.Lock()
	st := NodeSpeedStatus{Running: l.running, Done: l.done, Total: l.total, Bytes: l.bytes, BytesPerNode: l.perNode}
	l.mu.Unlock()
	if s.cfg.netName != nil {
		st.Mobile = networkKind(s.cfg.netName()).Code == "net.kind.mobile"
	}
	return st
}

// StartNodeSpeed starts the speed test of the servers req names and returns
// at once; the results arrive as "nodespeed" events: Reason "started" (Total
// servers, Bytes the cap of each), then "node" for each server (Fingerprint,
// Mbps, Bytes, Source, or Error), then "done" with Bytes, all that was
// downloaded, or "stopped" when it was ended early (StopNodeSpeed, a
// connection being made). The results are kept with the servers (NodeSpeed).
func (s *Service) StartNodeSpeed(req NodeSpeedRequest) (NodeSpeedStart, error) {
	st := s.cfg.Store
	if st == nil {
		return NodeSpeedStart{}, errors.New("no store")
	}
	cs := st.Settings().Cores
	mode, secs := cs.SpeedMode, cs.SpeedSeconds
	if req.Mode != "" {
		mode = req.Mode
	}
	if req.Seconds != 0 {
		secs = req.Seconds
	}
	if !slices.Contains(store.SpeedModes, mode) {
		return NodeSpeedStart{}, fmt.Errorf("mode: %q is not one of %v", mode, store.SpeedModes)
	}
	if !slices.Contains(store.SpeedDurations, secs) {
		return NodeSpeedStart{}, fmt.Errorf("seconds: %d is not one of %v", secs, store.SpeedDurations)
	}
	limit := req.Bytes
	if limit == 0 {
		limit = int64(cs.SpeedMB) << 20
	}
	if limit < nodeSpeedMinBytes || limit > nodeSpeedMaxBytes {
		return NodeSpeedStart{}, fmt.Errorf("bytes: %d is outside %d to %d", limit, nodeSpeedMinBytes, nodeSpeedMaxBytes)
	}
	plan := nodeSpeedPlan{mode: mode, phase: time.Duration(secs) * time.Second, limit: limit}

	type ref struct{ sub, fp string }
	var nodes []node.Node
	var refs []ref
	known := map[string]bool{}
	for _, sub := range st.Subscriptions() {
		if req.Subscription != "" && sub.ID != req.Subscription {
			continue
		}
		fps := sub.Fingerprints()
		for i, n := range sub.Nodes {
			if sub.IsHidden(fps[i]) {
				continue // removed from the list by the user
			}
			known[sub.ID+"/"+fps[i]] = true
			if len(req.Nodes) > 0 && !slices.Contains(req.Nodes, fps[i]) {
				continue
			}
			nodes = append(nodes, n)
			refs = append(refs, ref{sub.ID, fps[i]})
		}
	}
	if req.Subscription != "" && len(known) == 0 {
		if _, ok := st.Subscription(req.Subscription); !ok {
			return NodeSpeedStart{}, errors.New("no such subscription")
		}
	}
	if len(nodes) == 0 {
		return NodeSpeedStart{}, ErrNoNodesToTest
	}

	// The two tests would compete for the line and spoil each other. The
	// latency test's lock is held until this one is marked running, so
	// that TestLatency, which looks under that lock, sees it.
	s.latency.mu.Lock()
	if s.latency.running {
		s.latency.mu.Unlock()
		return NodeSpeedStart{}, ErrTestRunning
	}

	l := &s.nodeSpeed
	l.mu.Lock()
	if l.running {
		l.mu.Unlock()
		s.latency.mu.Unlock()
		return NodeSpeedStart{}, ErrNodeSpeedRunning
	}
	s.loadNodeSpeedLocked()
	// Servers that left the subscriptions take their results along.
	for k := range l.results {
		if (req.Subscription == "" || strings.HasPrefix(k, req.Subscription+"/")) && !known[k] {
			delete(l.results, k)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.running, l.cancel = true, cancel
	l.done, l.total, l.bytes, l.perNode = 0, len(nodes), 0, limit
	l.mu.Unlock()
	s.latency.mu.Unlock()

	// Told before the test begins, so that no event of it comes first.
	s.hub.publish(Event{Kind: "nodespeed", Reason: "started", Subscription: req.Subscription, Total: len(nodes), Bytes: limit})
	go func() {
		defer cancel()
		fps := make([]string, len(refs))
		subs := make([]string, len(refs))
		for i, r := range refs {
			subs[i], fps[i] = r.sub, r.fp
		}
		s.runNodeSpeed(ctx, nodes, subs, fps, plan, req.Subscription)
	}()
	start := NodeSpeedStart{Total: len(nodes), Bytes: limit, Mode: mode, Seconds: secs}
	if mode == store.SpeedQuick {
		start.Estimate = limit * int64(len(nodes))
	}
	return start, nil
}

// StopNodeSpeed ends the running test early.
func (s *Service) StopNodeSpeed() { s.stopNodeSpeed() }

// nodeSpeedPlan is how a run measures: its mode (store.SpeedFull…), how
// long a phase lasts, and the quick test's cap.
type nodeSpeedPlan struct {
	mode  string
	phase time.Duration
	limit int64
}

func (s *Service) runNodeSpeed(ctx context.Context, nodes []node.Node, subs, fps []string, plan nodeSpeedPlan, subID string) {
	l := &s.nodeSpeed
	stopped := false
	defer func() {
		l.mu.Lock()
		total := l.bytes
		l.running, l.cancel = false, nil
		l.mu.Unlock()
		reason := "done"
		if stopped {
			reason = "stopped"
		}
		s.hub.publish(Event{Kind: "nodespeed", Reason: reason, Subscription: subID, Bytes: total, Total: len(nodes)})
	}()

	names := s.serverNames(ctx)
	addrs := s.resolveServers(ctx, nodes, names)
	sources := s.cfg.speedSources
	if sources == nil {
		sources = nodeSpeedSources
	}
	for i := range nodes {
		if ctx.Err() != nil {
			break
		}
		s.hub.publish(Event{Kind: "nodespeed", Reason: "testing", Subscription: subs[i], Fingerprint: fps[i]})
		var res NodeSpeed
		if plan.mode == store.SpeedQuick {
			res = s.measureNodeSpeed(ctx, &nodes[i], addrs[i], plan.limit, min(plan.phase, nodeSpeedWindow), sources)
		} else {
			res = s.measureNodeOokla(ctx, &nodes[i], addrs[i], plan, sources, subs[i], fps[i])
		}
		l.mu.Lock()
		l.bytes += res.Bytes // what a stopped server downloaded was used too
		l.mu.Unlock()
		if ctx.Err() != nil {
			break // stopped in the middle of this one: its figure is not whole
		}
		res.Subscription, res.Fingerprint, res.TestedAt = subs[i], fps[i], time.Now()
		if res.Error != "" && s.subLocked(res.Subscription) {
			res.Error, res.ErrorArgs = lockedError, nil
		}
		l.mu.Lock()
		l.results[res.Subscription+"/"+res.Fingerprint] = res
		l.done++
		s.saveNodeSpeedLocked()
		l.mu.Unlock()
		e := Event{Kind: "nodespeed", Reason: "node", Subscription: res.Subscription, Fingerprint: res.Fingerprint,
			Core: res.Core, Source: res.Source, Mbps: res.Mbps, UpMbps: res.UpMbps, Bytes: res.Bytes,
			LatencyMS: res.LatencyMS, TestServer: res.Server, TestCountry: res.Country}
		if res.Error != "" {
			e.Error, e.Code, e.Args = res.Error, res.ErrorCode, res.ErrorArgs
		}
		s.hub.publish(e)
	}
	stopped = ctx.Err() != nil
}

// measureNodeSpeed downloads through n's test core from the first of
// sources that sends anything.
func (s *Service) measureNodeSpeed(ctx context.Context, n *node.Node, serverAddr string, limit int64, window time.Duration, sources []speedSource) NodeSpeed {
	var res NodeSpeed
	k, err := s.sup.WithNodeProxy(ctx, n, serverAddr, func(ctx context.Context, proxy *url.URL) error {
		return quickSpeed(ctx, proxy, limit, window, sources, &res)
	})
	return res.finish(k, err)
}

// finish fills in the core a test ran on and, when it failed, why.
func (res NodeSpeed) finish(k core.Kind, err error) NodeSpeed {
	res.Core = string(k)
	if err != nil {
		m := msg.New("speed.nodata", "err", err)
		res.Error, res.ErrorCode, res.ErrorArgs = m.String(), m.Code, m.Args
	}
	return res
}

// quickSpeed downloads through proxy from the first of sources that sends
// anything, into res.
func quickSpeed(ctx context.Context, proxy *url.URL, limit int64, window time.Duration, sources []speedSource, res *NodeSpeed) error {
	tr := newTransport(proxy)
	tr.DisableCompression = true
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	var errs []error
	for _, src := range sources {
		if ctx.Err() != nil {
			break
		}
		mbps, got, err := downloadSpeed(ctx, client, src, limit, window)
		res.Bytes += got
		if err == nil {
			res.Mbps, res.Source = mbps, src.Name
			return nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", src.Name, err))
	}
	if len(errs) == 0 {
		return ctx.Err()
	}
	return errors.Join(errs...)
}

// nodeSpeedFallback caps the quick download a full or download test falls
// back to when speedtest.net cannot be used through a server.
const nodeSpeedFallback = 25 << 20

// measureNodeOokla measures n against the speedtest.net server nearest to
// its exit, as plan says, publishing the running rate as "nodespeed" events
// of Reason "rate".
func (s *Service) measureNodeOokla(ctx context.Context, n *node.Node, serverAddr string, plan nodeSpeedPlan, sources []speedSource, subID, fp string) NodeSpeed {
	var res NodeSpeed
	newTest := s.cfg.ookla
	if newTest == nil {
		newTest = newOoklaTest
	}
	k, err := s.sup.WithNodeProxy(ctx, n, serverAddr, func(ctx context.Context, proxy *url.URL) error {
		err := s.nodeOokla(ctx, newTest(proxy), plan, &res, subID, fp)
		if err == nil || !errors.Is(err, errOoklaUnusable) || ctx.Err() != nil || plan.mode == store.SpeedUpload {
			return err
		}
		// speedtest.net failed before it measured anything: the server is
		// measured the quick way instead, which Source names.
		res = NodeSpeed{Bytes: res.Bytes}
		return quickSpeed(ctx, proxy, nodeSpeedFallback, min(plan.phase, nodeSpeedWindow), sources, &res)
	})
	return res.finish(k, err)
}

// nodeOokla runs the phases plan asks for on t, into res.
func (s *Service) nodeOokla(ctx context.Context, t ooklaTest, plan nodeSpeedPlan, res *NodeSpeed, subID, fp string) error {
	defer t.Close()
	srv, err := t.Pick(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", errOoklaUnusable, err)
	}
	res.Server, res.Country = srv.Sponsor, srv.Country
	if res.Server == "" {
		res.Server = srv.Name
	} else if srv.Name != "" {
		res.Server += " (" + srv.Name + ")"
	}
	res.LatencyMS = max(srv.Latency.Milliseconds(), 1)
	res.Source = "speedtest.net"
	rate := func(phase string) func(int64) {
		return func(r int64) {
			e := Event{Kind: "nodespeed", Reason: "rate", Subscription: subID, Fingerprint: fp}
			if phase == "download" {
				e.DownRate = r
			} else {
				e.UpRate = r
			}
			s.hub.publish(e)
		}
	}
	if plan.mode != store.SpeedUpload {
		bps, err := s.ooklaPhase(ctx, t, "download", plan.phase, t.Download, rate("download"))
		moved := t.Moved()
		res.Bytes += moved
		if err != nil {
			if ctx.Err() == nil && moved == 0 {
				return fmt.Errorf("%w: %w", errOoklaUnusable, err)
			}
			return err
		}
		res.Mbps = mbpsOf(bps)
	}
	if plan.mode != store.SpeedDownload {
		bps, err := s.ooklaPhase(ctx, t, "upload", plan.phase, t.Upload, rate("upload"))
		res.Bytes += t.Moved()
		if err != nil {
			return err
		}
		res.UpMbps = mbpsOf(bps)
	}
	return nil
}

// mbpsOf is bytes per second in megabits per second, to a tenth.
func mbpsOf(bps int64) float64 { return math.Round(float64(bps)*8/1e5) / 10 }

// downloadSpeed downloads from src through client, at most limit bytes and
// for at most windowFor after the first byte, and returns the speed in
// megabits per second and the bytes received.
//
// The figure leaves out the start, which TCP slow start makes slow
// (nodeSpeedWarm), and the time a next piece of a chunked source takes to
// start coming: it counts the time bytes were arriving and nothing else,
// the way a long download shows its speed. When the download is over
// before the start is, it is the whole of it.
func downloadSpeed(ctx context.Context, client *http.Client, src speedSource, limit int64, windowFor time.Duration) (float64, int64, error) {
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var m meter
	began := time.Now()
	firstTimer := time.AfterFunc(nodeSpeedFirstByte, cancel)
	defer firstTimer.Stop()
	var window *time.Timer
	defer func() {
		if window != nil {
			window.Stop()
		}
	}()

	buf := make([]byte, 32<<10)
	var failure error
loop:
	for m.total < limit {
		size := limit - m.total
		target := src.URL
		if src.Chunk > 0 {
			size = min(size, src.Chunk)
			target = fmt.Sprintf(src.URL, size)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			failure = err
			break
		}
		resp, err := client.Do(req)
		if err != nil {
			failure = err
			break
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			failure = errors.New(resp.Status)
			break
		}
		body := io.LimitReader(resp.Body, size)
		var last time.Time
		for {
			k, err := body.Read(buf)
			now := time.Now()
			if k > 0 {
				if m.total == 0 {
					firstTimer.Stop()
					window = time.AfterFunc(windowFor, cancel)
				}
				m.add(int64(k), now, last)
				last = now
			}
			if err != nil {
				resp.Body.Close()
				if !errors.Is(err, io.EOF) {
					failure = err
					break loop
				}
				break
			}
		}
	}

	if m.total == 0 {
		if failure == nil {
			failure = errors.New("nothing came")
		}
		if err := parent.Err(); err != nil {
			failure = err
		} else if errors.Is(failure, context.Canceled) {
			failure = fmt.Errorf("nothing came in %d s", int(nodeSpeedFirstByte.Seconds()))
		}
		return 0, 0, failure
	}
	return m.mbps(began), m.total, nil
}

// meter works out a download's speed from the reads that make it.
type meter struct {
	total int64
	// timed: what came after the first read of each piece, and the time it
	// took; steady: of that, what came after the start was left out.
	timedBytes, steadyBytes int64
	timedDur, steadyDur     time.Duration
}

// add notes a read of k bytes at now; last is when the read before it, of
// the same piece, was, zero for the first of a piece.
func (m *meter) add(k int64, now, last time.Time) {
	m.total += k
	if last.IsZero() {
		return // the wait for the piece to start is not the line's speed
	}
	dt := now.Sub(last)
	if m.timedDur >= nodeSpeedWarm {
		m.steadyBytes += k
		m.steadyDur += dt
	}
	m.timedBytes += k
	m.timedDur += dt
}

func (m *meter) mbps(began time.Time) float64 {
	const mega = 1e6
	switch {
	case m.steadyDur >= nodeSpeedMinSteady:
		return float64(m.steadyBytes) * 8 / m.steadyDur.Seconds() / mega
	case m.timedDur > 0:
		return float64(m.timedBytes) * 8 / m.timedDur.Seconds() / mega
	}
	// Everything came in one read.
	return float64(m.total) * 8 / max(time.Since(began), time.Millisecond).Seconds() / mega
}
