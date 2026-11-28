package service

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"coreshift/engine/internal/core"
)

// The TUN layer reaches the gate with its key, which is new for each
// service, and so do the service's own requests.
func TestTUNLayerGetsTheKey(t *testing.T) {
	h := newHarness(t, nil)
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.tun.mu.Lock()
	o := h.tun.opts
	h.tun.mu.Unlock()
	if !o.UpstreamKey.Set() || o.UpstreamKey != h.svc.key || o.UpstreamUser != "" {
		t.Errorf("TUN upstream key does not match the gate's")
	}
	if in, ok := core.InboundOf(h.svc.proxyURL()); !ok || in.Key != h.svc.key || in.Addr != h.listen {
		t.Errorf("the service's own proxy is %s", h.svc.proxyURL().Redacted())
	}
	other := newHarness(t, nil)
	if other.svc.key == h.svc.key || other.svc.socks == h.svc.socks {
		t.Error("two services share a key or credentials")
	}
	// Nothing the service prints carries it.
	for e := range drainEvents(h) {
		if strings.Contains(e, h.svc.key.Password) {
			t.Errorf("an event carries the key: %s", e)
		}
	}
}

// drainEvents returns what the events so far would print.
func drainEvents(h *harness) map[string]bool {
	out := map[string]bool{}
	for {
		select {
		case e := <-h.events:
			out[e.Kind+" "+e.Line+" "+e.Error+" "+e.Reason] = true
		default:
			return out
		}
	}
}

// Without TUN the SOCKS port is the proxy programs are set to use, with no
// credentials to give (browsers cannot): it is open then; on Android it
// requires them. With TUN it takes the gate's key only and answers nothing
// else. The core behind it takes a key of its own in every case, which
// neither the TUN layer nor programs get.
func TestSOCKSPortIsOpenWithoutTUN(t *testing.T) {
	for _, c := range []struct {
		name         string
		tun, android bool
		wantOpen     bool
	}{
		{"TUN", true, false, false},
		{"proxy only", false, false, true},
		{"Android", false, true, false},
	} {
		h := newHarness(t, func(cfg *Config) { cfg.TUN, cfg.AppOutsideVPN = c.tun, c.android })
		if err := h.connect(t, trojanLink); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		get := func(proxy *url.URL) error {
			tr := &http.Transport{}
			core.SetProxy(tr, proxy)
			cl := &http.Client{Timeout: 5 * time.Second, Transport: tr}
			resp, err := cl.Get("http://health.test/generate_204")
			if err == nil {
				resp.Body.Close()
			}
			return err
		}
		auth := h.svc.sup.SOCKSAuth()
		if err := get(core.SOCKSAuth{}.ProxyURL(h.listen)); (err == nil) != c.wantOpen {
			t.Errorf("%s: without credentials: %v, want open %v", c.name, err, c.wantOpen)
		}
		err := get(auth.ProxyURL(h.listen))
		if c.tun {
			if err == nil {
				t.Errorf("%s: SOCKS with the credentials let through", c.name)
			}
			if err := get(h.svc.proxyURL()); err != nil {
				t.Errorf("%s: with the key: %v", c.name, err)
			}
		} else if err != nil {
			t.Errorf("%s: with the credentials: %v", c.name, err)
		}

		k := h.svc.Status().Core
		a, _ := core.ByKind(k)
		b, err := os.ReadFile(filepath.Join(h.svc.cfg.DataDir, "work", string(k), a.ConfigName()))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if strings.Contains(string(b), auth.Pass) || strings.Contains(string(b), h.svc.key.Password) || !strings.Contains(string(b), "2022-blake3") {
			t.Errorf("%s: the %s inbound does not have a key of its own", c.name, k)
		}
		corePort, _ := h.svc.sup.CoreListen()
		for _, u := range []*url.URL{core.SOCKSAuth{}.ProxyURL(corePort), auth.ProxyURL(corePort), core.Inbound{Addr: corePort, Key: h.svc.key}.URL()} {
			if err := get(u); err == nil {
				t.Errorf("%s: the core's own port let in a client of the gate", c.name)
			}
		}
		h.svc.Disconnect()
	}
}
