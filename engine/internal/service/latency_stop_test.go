package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"coreshift/engine/internal/ping"
	"coreshift/engine/internal/store"
)

// stopLinks is a subscription of n trojan servers on documentation addresses;
// the tests time them with fake pings, nothing leaves the computer.
func stopLinks(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "trojan://pw@203.0.113.%d:443?sni=t.example.com#S%d\n", i+1, i+1)
	}
	return b.String()
}

// slowPingAPI is a service whose pings answer in 50 ms, or, once slow is
// set, wait 400 ms for a timeout unless the test is stopped first.
func slowPingAPI(t *testing.T, slow *atomic.Bool) (*harness, string, []nodeView) {
	t.Helper()
	h, srv := newStoreAPI(t, func(c *Config) {
		c.lookup = func(_ context.Context, host string, _ netip.AddrPort) (netip.Addr, error) {
			return netip.ParseAddr(host)
		}
		c.physical = func() (ping.Bind, error) { return ping.Bind{}, nil }
		c.tcpPing = func(ctx context.Context, ap netip.AddrPort, _ ping.Bind) (time.Duration, error) {
			if slow.Load() {
				select {
				case <-ctx.Done():
					return 0, ctx.Err()
				case <-time.After(400 * time.Millisecond):
					return 0, errors.New("dial tcp: i/o timeout")
				}
			}
			return 50 * time.Millisecond, nil
		}
	})
	chooseLatencyTest(t, h, srv, store.LatencyPing)
	var sub subscriptionView
	callJSON(t, srv, "POST", "/v1/subscriptions", map[string]string{"content": stopLinks(40)}, &sub)
	return h, sub.ID, sub.Nodes
}

// A test stopped midway (a connection being made stops it) leaves the
// servers it did not get to as they were: their earlier results stay, and
// no "context canceled" takes their place.
func TestLatencyStoppedKeepsEarlierResults(t *testing.T) {
	var slow atomic.Bool
	h, subID, nodes := slowPingAPI(t, &slow)
	if _, err := h.svc.TestLatency(context.Background(), subID); err != nil {
		t.Fatal(err)
	}
	slow.Store(true)
	events, unsub := h.svc.Subscribe(false)
	defer unsub()
	time.AfterFunc(150*time.Millisecond, h.svc.StopLatencyTest)
	res, err := h.svc.TestLatency(context.Background(), subID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 {
		t.Errorf("a stopped test returned %d results: %+v", len(res), res[0])
	}
	for _, n := range nodes {
		r, ok := h.svc.Latency(subID, n.Fingerprint)
		if !ok || r.Error != "" || r.LatencyMS != 50 {
			t.Fatalf("%s after a stopped test: %+v", n.Name, r)
		}
	}
	for {
		select {
		case e := <-events:
			if e.Kind != "latency" {
				continue
			}
			if e.Error != "" {
				t.Fatalf("event of a stopped test: %+v", e)
			}
			if e.Reason == "finished" {
				if e.Line != "stopped" {
					t.Errorf("finished: %+v", e)
				}
				return
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no finished event")
		}
	}
}

// Out of time, a test leaves the servers it did not get to untested, not
// failed: "context deadline exceeded" is no verdict on a server.
func TestLatencyDeadlineLeavesRestUntested(t *testing.T) {
	var slow atomic.Bool
	h, subID, nodes := slowPingAPI(t, &slow)
	slow.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	res, err := h.svc.TestLatency(ctx, subID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if strings.Contains(r.Error, "deadline") || strings.Contains(r.Error, "canceled") {
			t.Fatalf("result: %+v", r)
		}
	}
	for _, n := range nodes {
		if r, ok := h.svc.Latency(subID, n.Fingerprint); ok && (strings.Contains(r.Error, "deadline") || strings.Contains(r.Error, "canceled")) {
			t.Fatalf("%s: %+v", n.Name, r)
		}
	}
}

// The limit of a whole test grows with the list, so that a long one is not
// cut short; a short one keeps five minutes.
func TestLatencyBudgetGrowsWithList(t *testing.T) {
	if d := latencyBudget(10, "linux"); d != 5*time.Minute {
		t.Errorf("10 servers: %v", d)
	}
	if d := latencyBudget(500, "android"); d < 30*time.Minute {
		t.Errorf("500 servers on a phone: %v", d)
	}
	if latencyBudget(500, "linux") <= 5*time.Minute {
		t.Error("500 servers on a computer: no more than five minutes")
	}
}

// DELETE /v1/latency stops the test, keeping what it had.
func TestLatencyStopEndpoint(t *testing.T) {
	h, srv := newStoreAPI(t, func(c *Config) {
		c.lookup = func(_ context.Context, host string, _ netip.AddrPort) (netip.Addr, error) {
			return netip.ParseAddr(host)
		}
		c.physical = func() (ping.Bind, error) { return ping.Bind{}, nil }
		c.tcpPing = func(ctx context.Context, _ netip.AddrPort, _ ping.Bind) (time.Duration, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		}
	})
	chooseLatencyTest(t, h, srv, store.LatencyPing)
	var sub subscriptionView
	callJSON(t, srv, "POST", "/v1/subscriptions", map[string]string{"content": stopLinks(5)}, &sub)
	done := make(chan int, 1)
	go func() {
		var res []NodeLatency
		done <- callJSON(t, srv, "POST", "/v1/latency", map[string]string{"subscription": sub.ID}, &res)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.svc.latency.mu.Lock()
		running := h.svc.latency.running
		h.svc.latency.mu.Unlock()
		if running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the test did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code := callJSON(t, srv, "DELETE", "/v1/latency", nil, nil); code != http.StatusNoContent {
		t.Fatalf("DELETE: %d", code)
	}
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Errorf("POST after the stop: %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the test went on after DELETE")
	}
}

// The latency test and the servers' speed test do not run at once: each
// would spoil the other's figures.
func TestLatencyAndNodeSpeedExclusive(t *testing.T) {
	h, srv := newStoreAPI(t, func(c *Config) {
		c.tcpPing = func(context.Context, netip.AddrPort, ping.Bind) (time.Duration, error) {
			return 30 * time.Millisecond, nil
		}
		c.physical = func() (ping.Bind, error) { return ping.Bind{}, nil }
	})
	chooseLatencyTest(t, h, srv, store.LatencyPing)
	var sub subscriptionView
	callJSON(t, srv, "POST", "/v1/subscriptions", map[string]string{"content": stopLinks(2)}, &sub)

	h.svc.nodeSpeed.mu.Lock()
	h.svc.nodeSpeed.running = true
	h.svc.nodeSpeed.mu.Unlock()
	if code := callJSON(t, srv, "POST", "/v1/latency", map[string]string{"subscription": sub.ID}, nil); code != http.StatusConflict {
		t.Errorf("latency during the speed test: %d, want 409", code)
	}
	h.svc.nodeSpeed.mu.Lock()
	h.svc.nodeSpeed.running = false
	h.svc.nodeSpeed.mu.Unlock()

	h.svc.latency.mu.Lock()
	h.svc.latency.running = true
	h.svc.latency.mu.Unlock()
	if code := callJSON(t, srv, "POST", "/v1/speedtest/nodes", map[string]string{"subscription": sub.ID}, nil); code != http.StatusConflict {
		t.Errorf("speed test during the latency test: %d, want 409", code)
	}
	h.svc.latency.mu.Lock()
	h.svc.latency.running = false
	h.svc.latency.mu.Unlock()
}

// The kind of a failure follows from the ping's error and the core's.
func TestLatencyCode(t *testing.T) {
	timeout := fmt.Errorf("xray: %w", context.DeadlineExceeded)
	for _, c := range []struct {
		ping, proxy error
		want        string
	}{
		{&resolveError{host: "x.example.com", err: errors.New("no such host")}, timeout, codeLatencyNoAddress},
		{errors.New("TCP: dial tcp 203.0.113.1:443: connect: connection refused"), timeout, codeLatencyRefused},
		{errors.New("TCP: dial tcp 203.0.113.1:443: i/o timeout"), timeout, codeLatencyTimeout},
		{nil, timeout, codeLatencyTimeout},
		{nil, errors.New("xray: health.test: unexpected response 503"), codeLatencyFailed},
	} {
		if got := latencyCode(c.ping, c.proxy); got != c.want {
			t.Errorf("ping %v, proxy %v: %s, want %s", c.ping, c.proxy, got, c.want)
		}
	}
}
