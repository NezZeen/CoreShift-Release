package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"coreshift/engine/internal/node"
	"coreshift/engine/internal/store"
	"coreshift/engine/internal/supervisor"
)

func trojan(name, host string) node.Node {
	return node.Node{Name: name, Protocol: node.Trojan, Server: host, Port: 443, Password: "pw"}
}

func fps(nodes []node.Node) []string {
	out := make([]string, len(nodes))
	for i := range nodes {
		out[i] = nodes[i].Fingerprint()
	}
	return out
}

func TestPickNext(t *testing.T) {
	nodes := []node.Node{trojan("a", "a.example"), trojan("b", "b.example"), trojan("c", "c.example"), trojan("d", "d.example")}
	fp := func(i int) string { return nodes[i].Fingerprint() }
	any := func(node.Node) bool { return true }

	for name, tc := range map[string]struct {
		from  int
		tried map[string]bool
		ok    func(node.Node) bool
		want  string
	}{
		"the next in the list":         {from: 0, ok: any, want: "b"},
		"wraps round to the first":     {from: 3, ok: any, want: "a"},
		"skips the ones tried":         {from: 0, tried: map[string]bool{fp(1): true}, ok: any, want: "c"},
		"skips the ones not accepted":  {from: 0, ok: func(n node.Node) bool { return n.Name != "b" }, want: "c"},
		"comes back to an earlier one": {from: 2, tried: map[string]bool{fp(3): true}, ok: any, want: "a"},
		"nothing is left":              {from: 0, tried: map[string]bool{fp(1): true, fp(2): true, fp(3): true}, ok: any, want: ""},
	} {
		got, ok := pickNext(nodes, fps(nodes), fp(tc.from), tc.tried, tc.ok)
		if (tc.want == "") == ok || got.Name != tc.want {
			t.Errorf("%s: got %q (%v), want %q", name, got.Name, ok, tc.want)
		}
	}
	// The server is not in the list any more: begin at the first.
	if got, ok := pickNext(nodes, fps(nodes), "gone", nil, any); !ok || got.Name != "a" {
		t.Errorf("a server missing from the list: got %q, want the first", got.Name)
	}
}

// The user's server went down: the servers the last latency test found
// working come first, fastest first and those tested through their core
// before those only pinged; the untested next, in list order from the
// current one; those that failed last.
func TestByLastLatency(t *testing.T) {
	nodes := []node.Node{
		trojan("current", "a.example"), trojan("dead", "b.example"), trojan("untested1", "c.example"),
		trojan("slow", "d.example"), trojan("fast", "e.example"), trojan("tcp-fast", "f.example"), trojan("untested2", "g.example"),
	}
	results := map[string]NodeLatency{
		nodes[1].Fingerprint(): {Error: "no reply", Method: methodProxy},
		nodes[3].Fingerprint(): {LatencyMS: 900, Method: methodProxy},
		nodes[4].Fingerprint(): {LatencyMS: 30, Method: methodProxy},
		nodes[5].Fingerprint(): {LatencyMS: 10, Method: methodTCP},
	}
	last := func(fp string) (NodeLatency, bool) { r, ok := results[fp]; return r, ok }
	got, gotFps := byLastLatency(nodes, fps(nodes), nodes[0].Fingerprint(), last)
	var names []string
	for _, n := range got {
		names = append(names, n.Name)
	}
	want := []string{"fast", "slow", "tcp-fast", "untested1", "untested2", "dead"}
	if !slices.Equal(names, want) || len(gotFps) != len(want) || gotFps[0] != nodes[4].Fingerprint() {
		t.Fatalf("order %v, want %v", names, want)
	}
	if next, _ := pickNext(got, gotFps, "", nil, func(node.Node) bool { return true }); next.Name != "fast" {
		t.Errorf("next: %s", next.Name)
	}
}

// panelJSON is an Xray JSON subscription as Remnawave serves it: a balancer
// over the outbounds tagged "proxy…", and one more server, "fixed", outside it.
const panelJSON = `{
  "routing": {"balancers": [{"tag": "Super_Balancer", "selector": ["proxy"], "strategy": {"type": "leastLoad"}, "fallbackTag": "direct"}]},
  "outbounds": [
    {"tag": "proxy",   "protocol": "trojan", "settings": {"servers": [{"address": "203.0.113.1", "port": 443, "password": "pw"}]}, "streamSettings": {"security": "tls"}},
    {"tag": "proxy-2", "protocol": "trojan", "settings": {"servers": [{"address": "203.0.113.2", "port": 443, "password": "pw"}]}, "streamSettings": {"security": "tls"}},
    {"tag": "proxy-3", "protocol": "trojan", "settings": {"servers": [{"address": "203.0.113.3", "port": 443, "password": "pw"}]}, "streamSettings": {"security": "tls"}},
    {"tag": "fixed",   "protocol": "trojan", "settings": {"servers": [{"address": "203.0.113.4", "port": 443, "password": "pw"}]}, "streamSettings": {"security": "tls"}},
    {"tag": "direct", "protocol": "freedom"}
  ]
}`

// plainLinks is a subscription of links: no automatic selection.
const plainLinks = "trojan://pw@203.0.113.1:443#proxy\ntrojan://pw@203.0.113.2:443#proxy-2\ntrojan://pw@203.0.113.3:443#proxy-3"

// switchHarness adds the subscription and connects its server named first.
func switchHarness(t *testing.T, content, first string, mutate ...func(*Config, *store.Settings)) (*harness, *store.Store, store.Subscription) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "store.json"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	set := st.Settings()
	// The health checks must not interfere: the test sends the events itself.
	set.Cores.HealthURL, set.Cores.HealthIntervalS, set.Cores.HealthFailures = "http://health.test/generate_204", 3600, 2
	for _, m := range mutate {
		m(nil, &set)
	}
	if _, err := st.SetSettings(set); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(c *Config) {
		c.Store = st
		for _, m := range mutate {
			m(c, nil)
		}
	})
	sub, err := st.Add(context.Background(), store.AddRequest{Name: "s", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range sub.Nodes {
		if n.Name == first {
			if _, err := st.Select(sub.ID, n.Fingerprint(), n.Name); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := h.svc.ConnectSelected(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, Connected, 10*time.Second)
	firstHealthCheck(t, h)
	return h, st, sub
}

// firstHealthCheck waits for the supervisor's own first check of the fresh
// core, which comes right away whatever the interval. It passes (the fake
// core answers), and a pass clears the server's problem: a test that
// reports the server down itself must do so after it, not race it.
func firstHealthCheck(t *testing.T, h *harness) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); h.svc.healthOK.Load() == 0; {
		if time.Now().After(deadline) {
			t.Fatalf("no health check passed; status %+v", h.svc.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	// healthOK is stored as the handler starts; the rest of it (clearing
	// the problem) takes microseconds.
	time.Sleep(50 * time.Millisecond)
}

// serverNotAnswering is what the supervisor reports when the connection
// fails its checks and no core does better.
func serverNotAnswering(h *harness) {
	// A real report comes many seconds after a switch; here it must not
	// overtake the end of the one before.
	for i := 0; i < 500; i++ {
		h.svc.fo.mu.Lock()
		busy := h.svc.fo.running
		h.svc.fo.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.svc.onSupervisorEvent(supervisor.Event{Kind: supervisor.EventNoBetter, Err: errors.New("health check failed")})
}

func waitNode(t *testing.T, h *harness, name string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if st := h.svc.Status(); st.State == Connected && st.Node == name {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("never connected to %q; status %+v", name, h.svc.Status())
}

func TestFailoverGoesDownThePanelsGroup(t *testing.T) {
	h, st, sub := switchHarness(t, panelJSON, "proxy")
	if len(sub.Auto) != 3 {
		t.Fatalf("the group has %d servers, want the three proxy-*: %v", len(sub.Auto), sub.Auto)
	}

	serverNotAnswering(h)
	waitNode(t, h, "proxy-2")
	if sel, _, _ := st.Selected(); sel.Name != "proxy-2" {
		t.Errorf("selection = %q, want it to follow the connection", sel.Name)
	}
	serverNotAnswering(h)
	waitNode(t, h, "proxy-3")
	// Past the end it comes round to the first, and never to the server
	// the panel left out of the group.
	h.svc.onSupervisorEvent(supervisor.Event{Kind: supervisor.EventHealth, Latency: time.Millisecond})
	serverNotAnswering(h)
	waitNode(t, h, "proxy")
}

// When every other server of the round was tried, the connection stays and
// the UI is told. (The test's core answers its checks, which would end a
// round at once, so the round is set up by hand.)
func TestFailoverStopsWhenNoServerIsLeft(t *testing.T) {
	h, _, sub := switchHarness(t, panelJSON, "proxy")
	h.svc.fo.markTried(sub.Nodes[1].Fingerprint())
	h.svc.fo.markTried(sub.Nodes[2].Fingerprint())

	events, unsubscribe := h.svc.Subscribe(false)
	defer unsubscribe()
	serverNotAnswering(h)
	deadline := time.After(10 * time.Second)
	for {
		select {
		case e := <-events:
			if e.Kind == "failover" {
				if e.Error == "" {
					t.Fatalf("switched to %q although every other server was tried", e.Line)
				}
				if st := h.svc.Status(); st.State != Connected || st.Node != "proxy" {
					t.Errorf("status after giving up = %+v, want to stay on proxy", st)
				}
				return
			}
		case <-deadline:
			t.Fatal("no failover event said that no server answers")
		}
	}
}

func TestFailoverAnnouncesTheSwitch(t *testing.T) {
	h, _, _ := switchHarness(t, panelJSON, "proxy")
	events, unsubscribe := h.svc.Subscribe(false)
	defer unsubscribe()
	serverNotAnswering(h)
	deadline := time.After(20 * time.Second)
	for {
		select {
		case e := <-events:
			if e.Kind == "failover" {
				if e.From != "proxy" || e.Line != "proxy-2" || e.Error != "" {
					t.Errorf("event = %+v, want proxy → proxy-2", e)
				}
				return
			}
		case <-deadline:
			t.Fatal("no failover event")
		}
	}
}

func TestFailoverRoundRestartsWhenAServerAnswers(t *testing.T) {
	h, _, _ := switchHarness(t, panelJSON, "proxy")
	serverNotAnswering(h)
	waitNode(t, h, "proxy-2")
	// proxy-2 answers its check: the round is over, and when it fails later
	// the first server gets another chance.
	h.svc.onSupervisorEvent(supervisor.Event{Kind: supervisor.EventHealth, Latency: time.Millisecond})
	serverNotAnswering(h)
	waitNode(t, h, "proxy-3")
	h.svc.onSupervisorEvent(supervisor.Event{Kind: supervisor.EventHealth, Latency: time.Millisecond})
	serverNotAnswering(h)
	waitNode(t, h, "proxy")
}

// hysteriaPanelJSON is a Remnawave group with Hysteria2 servers in it: one
// with a pinned certificate, which xray runs, and one whose certificate is
// not checked, which xray cannot run (Xray dropped allowInsecure), so it
// goes to sing-box.
const hysteriaPanelJSON = `{
  "routing": {"balancers": [{"tag": "auto", "selector": ["proxy"], "strategy": {"type": "leastPing"}}]},
  "outbounds": [
    {"tag": "proxy", "protocol": "trojan", "settings": {"servers": [{"address": "203.0.113.1", "port": 443, "password": "pw"}]}, "streamSettings": {"security": "tls"}},
    {"tag": "proxy-2", "protocol": "hysteria", "settings": {"version": 2, "address": "203.0.113.2", "port": 443},
     "streamSettings": {"network": "hysteria", "security": "tls", "hysteriaSettings": {"version": 2, "auth": "pw"},
       "tlsSettings": {"serverName": "hy.example", "pinnedPeerCertSha256": "21140e7cd89135e97d3f9c4b89a154063351b277e03fd696469fdfed12fd43d0"}}},
    {"tag": "proxy-3", "protocol": "hysteria", "settings": {"version": 2, "address": "203.0.113.3", "port": 443},
     "streamSettings": {"network": "hysteria", "security": "tls", "hysteriaSettings": {"version": 2, "auth": "pw"},
       "tlsSettings": {"serverName": "hy.example", "allowInsecure": true}}},
    {"tag": "direct", "protocol": "freedom"}
  ]
}`

func TestFailoverReachesHysteria2ServersOfTheGroup(t *testing.T) {
	h, _, sub := switchHarness(t, hysteriaPanelJSON, "proxy")
	if len(sub.Auto) != 3 {
		t.Fatalf("the group has %d servers, want all three: %v", len(sub.Auto), sub.Auto)
	}
	serverNotAnswering(h)
	waitNode(t, h, "proxy-2")
	if st := h.svc.Status(); st.Protocol != "hysteria2" || st.Core != "xray" {
		t.Errorf("status = %+v, want hysteria2 on xray", st)
	}
	serverNotAnswering(h)
	waitNode(t, h, "proxy-3")
	if st := h.svc.Status(); st.Protocol != "hysteria2" || st.Core != "sing-box" {
		t.Errorf("status = %+v, want hysteria2 on sing-box", st)
	}
}

// Without a group from the panel nothing moves by itself.
func TestNoFailoverWithoutAnAutomaticSelection(t *testing.T) {
	h, _, sub := switchHarness(t, plainLinks, "proxy")
	if len(sub.Auto) != 0 {
		t.Fatalf("a list of links has a group: %v", sub.Auto)
	}
	serverNotAnswering(h)
	time.Sleep(300 * time.Millisecond)
	if st := h.svc.Status(); st.State != Connected || st.Node != "proxy" {
		t.Errorf("status = %+v: the connection must stay", st)
	}
}

// A server the panel kept out of the group is the user's own pick.
func TestNoFailoverFromAServerOutsideTheGroup(t *testing.T) {
	h, _, _ := switchHarness(t, panelJSON, "fixed")
	serverNotAnswering(h)
	time.Sleep(300 * time.Millisecond)
	if st := h.svc.Status(); st.State != Connected || st.Node != "fixed" {
		t.Errorf("status = %+v: the connection must stay", st)
	}
}

func TestNoFailoverForAPastedLink(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "store.json"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(c *Config) { c.Store = st })
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	serverNotAnswering(h)
	time.Sleep(300 * time.Millisecond)
	if got := h.svc.Status(); got.State != Connected || got.Node != "Trojan" {
		t.Errorf("status = %+v: a one-off link has no list to move down", got)
	}
}
