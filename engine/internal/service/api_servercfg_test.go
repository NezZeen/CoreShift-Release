package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"coreshift/engine/internal/core"
)

// realCores finds the cores shipped in testdata/bin for this system; the
// tests that need the cores' own check skip without them.
func realCores(t *testing.T) map[core.Kind]string {
	t.Helper()
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	out := map[core.Kind]string{}
	for k, pat := range map[core.Kind]string{
		core.Xray:    "xray-*/xray" + exe,
		core.SingBox: "sing-box-*/sing-box" + exe,
	} {
		m, _ := filepath.Glob(filepath.Join("..", "..", "testdata", "bin", pat))
		if len(m) == 0 {
			t.Skipf("no %s in testdata/bin", k)
		}
		abs, err := filepath.Abs(m[0])
		if err != nil || func() bool { _, e := os.Stat(abs); return e != nil }() {
			t.Skipf("no %s in testdata/bin", k)
		}
		out[k] = abs
	}
	return out
}

type cfgFixture struct {
	srv   *httptest.Server
	subID string
	fp    string // Trojan
	panel *httptest.Server
	body  *string
}

func newCfgFixture(t *testing.T, header http.Header) *cfgFixture {
	t.Helper()
	bins := realCores(t)
	body := trojanLink + "\n" + hy2Link
	f := &cfgFixture{body: &body}
	f.panel = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range header {
			w.Header()[k] = v
		}
		w.Write([]byte(*f.body))
	}))
	t.Cleanup(f.panel.Close)
	_, f.srv = newStoreAPI(t, func(c *Config) { c.Binaries = bins })
	code, added := rawCall(t, f.srv, "POST", "/v1/subscriptions", `{"url":"`+f.panel.URL+`/sub/TOKEN-ABC123"}`)
	if code != http.StatusCreated {
		t.Fatalf("add: %d %s", code, added)
	}
	f.subID = idOf(t, added)
	var sub struct {
		Nodes []struct{ Fingerprint, Name string }
	}
	callJSON(t, f.srv, "GET", "/v1/subscriptions/"+f.subID, nil, &sub)
	f.fp = sub.Nodes[0].Fingerprint
	return f
}

func (f *cfgFixture) path(tail string) string {
	return "/v1/servers/" + f.subID + "/" + f.fp + "/config" + tail
}

func (f *cfgFixture) get(t *testing.T, kind string) (c serverConfigView) {
	t.Helper()
	code, body := rawCall(t, f.srv, "GET", f.path("?core="+kind), "")
	if code != http.StatusOK {
		t.Fatalf("get %s: %d %s", kind, code, body)
	}
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// edit returns the editor's text of the Trojan server with a marker.
func (f *cfgFixture) edit(t *testing.T, kind, marker string) string {
	t.Helper()
	var m map[string]any
	json.Unmarshal([]byte(f.get(t, kind).Subscription), &m)
	if kind == "sing-box" {
		m["connect_timeout"] = "5s" // sing-box refuses fields it does not know
	} else {
		m["marker"] = marker
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return string(b)
}

func (f *cfgFixture) put(t *testing.T, path, kind, text string) (int, string) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"core": kind, "outbound": text})
	return rawCall(t, f.srv, "PUT", path, string(b))
}

func TestServerConfigSavesAndRenders(t *testing.T) {
	f := newCfgFixture(t, nil)
	for _, kind := range []string{"xray", "sing-box"} {
		v := f.get(t, kind)
		if v.Edited || v.Outbound != v.Subscription || !strings.Contains(v.Outbound, `"tag": "proxy"`) || !v.Installed {
			t.Fatalf("%s untouched: %+v", kind, v)
		}
		mk := map[string]string{"xray": "mine-xray", "sing-box": "connect_timeout"}[kind]
		code, body := f.put(t, f.path(""), kind, f.edit(t, kind, mk))
		if code != http.StatusOK {
			t.Fatalf("%s put: %d %s", kind, code, body)
		}
		v = f.get(t, kind)
		if !v.Edited || !v.Pinned || v.Conflict || !strings.Contains(v.Outbound, mk) || strings.Contains(v.Subscription, mk) {
			t.Errorf("%s after save: %+v", kind, v)
		}
		// The whole config carries the edit, and not the engine's key.
		if !strings.Contains(v.Full, mk) || !strings.Contains(v.Full, "********") {
			t.Errorf("%s full config:\n%s", kind, v.Full)
		}
	}
	// The list says which servers have their own JSON, and the chain is
	// pinned to the edited core (both are edited here).
	var sub subscriptionView
	callJSON(t, f.srv, "GET", "/v1/subscriptions/"+f.subID, nil, &sub)
	if len(sub.Nodes[0].Edited) != 2 || len(sub.Nodes[1].Edited) != 0 {
		t.Errorf("edited: %v / %v", sub.Nodes[0].Edited, sub.Nodes[1].Edited)
	}

	// Back to the subscription's.
	for _, kind := range []string{"xray", "sing-box"} {
		if code, body := rawCall(t, f.srv, "DELETE", f.path("?core="+kind), ""); code != http.StatusOK {
			t.Fatalf("delete: %d %s", code, body)
		}
		if v := f.get(t, kind); v.Edited || strings.Contains(v.Full, "mine-") || strings.Contains(v.Full, "connect_timeout") {
			t.Errorf("%s after reset: %+v", kind, v)
		}
	}
	sub = subscriptionView{}
	callJSON(t, f.srv, "GET", "/v1/subscriptions/"+f.subID, nil, &sub)
	if len(sub.Nodes[0].Edited) != 0 {
		t.Errorf("still edited: %v", sub.Nodes[0].Edited)
	}
}

func TestServerConfigPinsTheEditedCore(t *testing.T) {
	f := newCfgFixture(t, nil)
	var before, after subscriptionView
	callJSON(t, f.srv, "GET", "/v1/subscriptions/"+f.subID, nil, &before)
	if len(before.Nodes[0].Cores) < 2 {
		t.Fatalf("cores before: %v", before.Nodes[0].Cores)
	}
	f.put(t, f.path(""), "sing-box", f.edit(t, "sing-box", "x"))
	callJSON(t, f.srv, "GET", "/v1/subscriptions/"+f.subID, nil, &after)
	if got := after.Nodes[0].Cores; len(got) != 1 || got[0] != core.SingBox {
		t.Errorf("cores after: %v", got)
	}
}

func TestServerConfigRefusesWithoutSaving(t *testing.T) {
	f := newCfgFixture(t, nil)
	for name, tc := range map[string]struct {
		kind, text string
		line       int
		errKind    string
	}{
		"syntax":       {"xray", "{\n  \"tag\": \"proxy\",\n  \"a\": ,\n}", 3, "syntax"},
		"not object":   {"xray", `["tag"]`, 1, "syntax"},
		"tag changed":  {"sing-box", `{"tag":"other","type":"direct"}`, 1, "syntax"},
		"core refuses": {"sing-box", `{"tag":"proxy","type":"no-such-protocol"}`, 0, "core"},
		"xray refuses": {"xray", `{"tag":"proxy","protocol":"no-such-protocol"}`, 0, "core"},
		"mihomo":       {"mihomo", `{}`, 0, ""},
	} {
		code, body := f.put(t, f.path(""), tc.kind, tc.text)
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, body)
			continue
		}
		var e struct {
			Error, Kind string
			Line        int
		}
		json.Unmarshal([]byte(body), &e)
		if e.Error == "" || e.Kind != tc.errKind || e.Line != tc.line {
			t.Errorf("%s: %s", name, body)
		}
		// The check without saving says the same.
		cb, _ := json.Marshal(map[string]any{"core": tc.kind, "outbound": tc.text})
		if code, _ := rawCall(t, f.srv, "POST", f.path("/check"), string(cb)); code != http.StatusBadRequest {
			t.Errorf("%s check: %d", name, code)
		}
	}
	for _, kind := range []string{"xray", "sing-box"} {
		if v := f.get(t, kind); v.Edited {
			t.Errorf("%s: a refused outbound was saved", kind)
		}
	}
	// A good one passes the check and is still not saved by it.
	cb, _ := json.Marshal(map[string]any{"core": "xray", "outbound": f.edit(t, "xray", "ok")})
	if code, body := rawCall(t, f.srv, "POST", f.path("/check"), string(cb)); code != http.StatusOK {
		t.Errorf("check: %d %s", code, body)
	}
	if f.get(t, "xray").Edited {
		t.Error("check saved")
	}
}

func TestServerConfigConflictAndLostServer(t *testing.T) {
	f := newCfgFixture(t, nil)
	if code, body := f.put(t, f.path(""), "xray", f.edit(t, "xray", "mine")); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	// The panel changes the Trojan server's password: a new fingerprint.
	*f.body = strings.Replace(trojanLink, "pw@", "pw2@", 1) + "\n" + hy2Link
	var sub subscriptionView
	if code := callJSON(t, f.srv, "POST", "/v1/subscriptions/"+f.subID+"/refresh", nil, &sub); code != http.StatusOK {
		t.Fatalf("refresh: %d", code)
	}
	if !sub.Nodes[0].Conflict || len(sub.Nodes[0].Edited) != 1 {
		t.Fatalf("no conflict in the list: %+v", sub.Nodes[0])
	}
	f.fp = sub.Nodes[0].Fingerprint
	v := f.get(t, "xray")
	if !v.Conflict || !strings.Contains(v.Outbound, "mine") || !strings.Contains(v.Subscription, "pw2") || strings.Contains(v.Subscription, `"pw"`) {
		t.Fatalf("conflict view: %+v", v)
	}
	// Keep mine.
	code, body := rawCall(t, f.srv, "POST", f.path("/resolve"), `{"core":"xray","action":"keep"}`)
	if code != http.StatusOK {
		t.Fatalf("keep: %d %s", code, body)
	}
	if v := f.get(t, "xray"); v.Conflict || !v.Edited {
		t.Errorf("after keep: %+v", v)
	}
	// Change it again, and take the subscription's.
	*f.body = strings.Replace(trojanLink, "pw@", "pw3@", 1) + "\n" + hy2Link
	callJSON(t, f.srv, "POST", "/v1/subscriptions/"+f.subID+"/refresh", nil, &sub)
	f.fp = sub.Nodes[0].Fingerprint
	if !f.get(t, "xray").Conflict {
		t.Fatal("no second conflict")
	}
	if code, body := rawCall(t, f.srv, "POST", f.path("/resolve"), `{"core":"xray","action":"subscription"}`); code != http.StatusOK {
		t.Fatalf("subscription: %d %s", code, body)
	}
	if v := f.get(t, "xray"); v.Edited || v.Conflict {
		t.Errorf("after taking the subscription's: %+v", v)
	}

	// An edit whose server is gone from the subscription.
	f.put(t, f.path(""), "xray", f.edit(t, "xray", "mine2"))
	*f.body = hy2Link
	callJSON(t, f.srv, "POST", "/v1/subscriptions/"+f.subID+"/refresh", nil, &sub)
	if len(sub.LostEdits) != 1 || sub.LostEdits[0].Core != "xray" || sub.LostEdits[0].Name != "Trojan" {
		t.Fatalf("lost edits: %+v", sub.LostEdits)
	}
	l := sub.LostEdits[0]
	code, body = rawCall(t, f.srv, "DELETE", "/v1/subscriptions/"+f.subID+"/overrides?name="+l.Name+"&core="+l.Core+"&fingerprint="+l.Fingerprint, "")
	if code != http.StatusOK || strings.Contains(body, "lost_edits") {
		t.Errorf("drop: %d %s", code, body)
	}
}

func TestServerConfigRefusesLockedSubscriptions(t *testing.T) {
	// The subscription is locked by hide-settings; the edit was made before.
	f := newCfgFixture(t, http.Header{})
	f.put(t, f.path(""), "xray", f.edit(t, "xray", "mine"))
	hide := http.Header{"Hide-Settings": {"1"}}
	f.panel.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Hide-Settings"] = hide["Hide-Settings"]
		w.Write([]byte(*f.body))
	})
	var sub subscriptionView
	callJSON(t, f.srv, "POST", "/v1/subscriptions/"+f.subID+"/refresh", nil, &sub)
	if !sub.Locked {
		t.Fatal("not locked")
	}
	noEdit := func(what, body string) {
		noSecrets(t, what, body, "203.0.113.5", `"password"`, "mine", "pw")
	}
	for _, req := range [][3]string{
		{"GET", f.path("?core=xray"), ""},
		{"PUT", f.path(""), `{"core":"xray","outbound":"{\"tag\":\"proxy\"}"}`},
		{"DELETE", f.path("?core=xray"), ""},
		{"POST", f.path("/check"), `{"core":"xray","outbound":"{}"}`},
		{"POST", f.path("/resolve"), `{"core":"xray","action":"keep"}`},
		{"DELETE", "/v1/subscriptions/" + f.subID + "/overrides?name=Trojan&core=xray", ""},
	} {
		code, body := rawCall(t, f.srv, req[0], req[1], req[2])
		if code != http.StatusForbidden || !strings.Contains(body, "hidden") {
			t.Errorf("%s %s: %d %s", req[0], req[1], code, body)
		}
		noEdit(req[0]+" "+req[1], body)
	}
	// The listing shows neither the edit nor that there is one.
	_, list := rawCall(t, f.srv, "GET", "/v1/subscriptions/"+f.subID, "")
	noEdit("list", list)
	if strings.Contains(list, `"edited"`) || strings.Contains(list, "lost_edits") {
		t.Errorf("list: %s", list)
	}
}
