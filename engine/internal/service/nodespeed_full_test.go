package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"coreshift/engine/internal/store"
)

// ooklaRig is a store API whose servers are measured by fake as the full
// test does, with sources for its quick fallback.
func ooklaRig(t *testing.T, fake func(*Config), rs *rateServer, mode string) (*harness, *httptest.Server) {
	t.Helper()
	var sources []speedSource
	if rs != nil {
		sources = []speedSource{{Name: "fake", URL: "http://speed.test/down?bytes=%d", Chunk: 256 << 10}}
		u, _ := url.Parse(rs.URL)
		t.Setenv("FAKECORE_FORWARD", "speed.test="+u.Host)
	}
	h, srv := newStoreAPI(t, func(c *Config) {
		c.speedSources = sources
		fake(c)
		set := c.Store.Settings()
		set.Cores.SpeedMode, set.Cores.SpeedSeconds = mode, 3
		if _, err := c.Store.SetSettings(set); err != nil {
			t.Fatal(err)
		}
	})
	return h, srv
}

func nodeEvents(events []Event) []Event {
	var out []Event
	for _, e := range events {
		if e.Reason == "node" {
			out = append(out, e)
		}
	}
	return out
}

// The full test measures each server against the speedtest.net server
// nearest its exit, through the server: download, then upload, the bytes of
// both counted, the speedtest.net server named.
func TestNodeSpeedFullGoesThroughSpeedtestNet(t *testing.T) {
	f := &fakeOokla{server: helsinki, downRate: 50_000_000 / 8, upRate: 20_000_000 / 8, downMoved: 3 << 20, upMoved: 1 << 20, fixed: 50 * time.Millisecond}
	h, srv := ooklaRig(t, func(c *Config) { c.ookla = f.factory }, nil, store.SpeedFull)
	sub := addSpeedLinks(t, srv, speedLinks[:2])
	drain(h)

	var start NodeSpeedStart
	code := callJSON(t, srv, "POST", "/v1/speedtest/nodes", map[string]any{"subscription": sub.ID}, &start)
	if code != http.StatusAccepted || start.Total != 2 || start.Mode != store.SpeedFull || start.Seconds != 3 || start.Estimate != 0 {
		t.Fatalf("start: %d %+v", code, start)
	}
	events := waitSpeed(t, h)
	nodes := nodeEvents(events)
	if len(nodes) != 2 {
		t.Fatalf("node events: %+v", events)
	}
	for i, e := range nodes {
		if e.Error != "" || e.Mbps != 50 || e.UpMbps != 20 || e.Bytes != 4<<20 || e.LatencyMS != 23 ||
			e.TestServer != "Elisa (Helsinki)" || e.TestCountry != "Finland" || e.Source != "speedtest.net" || e.Core == "" {
			t.Errorf("node %d: %+v", i, e)
		}
	}
	if f.ups.Load() != 2 {
		t.Errorf("%d uploads, want one a server", f.ups.Load())
	}
	// Through the server's own test core, never directly.
	if p := f.proxy.Load(); p == nil || p.Host == "" {
		t.Errorf("speedtest.net was not reached through a proxy: %v", p)
	}
	if end := events[len(events)-1]; end.Reason != "done" || end.Bytes != 8<<20 {
		t.Errorf("last event %+v", end)
	}
	var got subscriptionView
	callJSON(t, srv, "GET", "/v1/subscriptions/"+sub.ID, nil, &got)
	for i, n := range got.Nodes {
		if n.SpeedMbps != 50 || n.SpeedUpMbps != 20 || n.SpeedLatencyMS != 23 || n.SpeedServer != "Elisa (Helsinki)" || n.SpeedCountry != "Finland" {
			t.Errorf("node view %d: %+v", i, n)
		}
	}
}

// Download only: no upload phase, and only the download's bytes.
func TestNodeSpeedDownloadOnly(t *testing.T) {
	f := &fakeOokla{server: helsinki, downRate: 10_000_000 / 8, downMoved: 2 << 20, upMoved: 9 << 20, fixed: 50 * time.Millisecond}
	h, srv := ooklaRig(t, func(c *Config) { c.ookla = f.factory }, nil, store.SpeedDownload)
	sub := addSpeedLinks(t, srv, speedLinks[:1])
	drain(h)
	if code := callJSON(t, srv, "POST", "/v1/speedtest/nodes", map[string]any{"subscription": sub.ID}, nil); code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	nodes := nodeEvents(waitSpeed(t, h))
	if len(nodes) != 1 || nodes[0].Mbps != 10 || nodes[0].UpMbps != 0 || nodes[0].Bytes != 2<<20 || f.ups.Load() != 0 {
		t.Errorf("download only: %+v, %d uploads", nodes, f.ups.Load())
	}
}

// Upload only, by the request rather than the setting.
func TestNodeSpeedUploadOnlyByRequest(t *testing.T) {
	f := &fakeOokla{server: helsinki, upRate: 8_000_000 / 8, downMoved: 5 << 20, upMoved: 1 << 20, fixed: 50 * time.Millisecond}
	h, srv := ooklaRig(t, func(c *Config) { c.ookla = f.factory }, nil, store.SpeedFull)
	sub := addSpeedLinks(t, srv, speedLinks[:1])
	drain(h)
	var start NodeSpeedStart
	if code := callJSON(t, srv, "POST", "/v1/speedtest/nodes", map[string]any{"subscription": sub.ID, "mode": "upload", "seconds": 5}, &start); code != http.StatusAccepted || start.Mode != "upload" || start.Seconds != 5 {
		t.Fatalf("start: %d %+v", code, start)
	}
	nodes := nodeEvents(waitSpeed(t, h))
	if len(nodes) != 1 || nodes[0].Mbps != 0 || nodes[0].UpMbps != 8 || nodes[0].Bytes != 1<<20 || nodes[0].Error != "" {
		t.Errorf("upload only: %+v", nodes)
	}
	for _, bad := range []map[string]any{{"mode": "turbo"}, {"seconds": 7}} {
		bad["subscription"] = sub.ID
		if code := callJSON(t, srv, "POST", "/v1/speedtest/nodes", bad, nil); code != http.StatusBadRequest {
			t.Errorf("%v: %d, want 400", bad, code)
		}
	}
}

// Where speedtest.net cannot be used through a server, a full test
// measures that server the quick way; an upload-only test has no such way
// and says why it failed.
func TestNodeSpeedFullFallsBackToQuick(t *testing.T) {
	shortNodeSpeed(t, time.Second, 100*time.Millisecond, 5*time.Second)
	rs := newRateServer(t, 64<<10, 0)
	h, srv := ooklaRig(t, func(c *Config) { c.ookla = noOokla }, rs, store.SpeedFull)
	sub := addSpeedLinks(t, srv, speedLinks[:1])
	drain(h)
	if code := callJSON(t, srv, "POST", "/v1/speedtest/nodes", map[string]any{"subscription": sub.ID}, nil); code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	nodes := nodeEvents(waitSpeed(t, h))
	if len(nodes) != 1 || nodes[0].Error != "" || nodes[0].Source != "fake" || nodes[0].Mbps <= 0 || nodes[0].UpMbps != 0 || nodes[0].TestServer != "" {
		t.Errorf("fallback: %+v", nodes)
	}

	if code := callJSON(t, srv, "POST", "/v1/speedtest/nodes", map[string]any{"subscription": sub.ID, "mode": "upload"}, nil); code != http.StatusAccepted {
		t.Fatalf("start: %d", code)
	}
	nodes = nodeEvents(waitSpeed(t, h))
	if len(nodes) != 1 || nodes[0].Error == "" || !strings.Contains(nodes[0].Error, "speedtest.net") || nodes[0].Code != "speed.nodata" {
		t.Errorf("upload without speedtest.net: %+v", nodes)
	}
}
