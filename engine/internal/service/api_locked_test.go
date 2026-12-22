package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"filippo.io/age"

	"coreshift/engine/internal/linkkey"
)

func rawCall(t *testing.T, srv *httptest.Server, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// secrets are what a locked subscription must never show: the panel's
// address and token, and the servers' addresses and ports.
func noSecrets(t *testing.T, what, body string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(body, s) {
			t.Errorf("%s shows %q: %s", what, s, body)
		}
	}
}

const lockedList = trojanLink + "\n" + hy2Link

// lockedCases are the ways a subscription gets locked.
func lockedCases(t *testing.T) map[string]struct {
	header http.Header
	body   func() []byte
	add    func(panelURL string) string // what the app sends as "url"
} {
	x, _ := age.GenerateX25519Identity()
	pq, _ := age.GenerateHybridIdentity()
	linkkey.SetForTest(t, x.String()+","+pq.String())
	sealed := func(rc string) func() []byte {
		return func() []byte {
			b, err := linkkey.Encrypt([]byte(lockedList), rc, true)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
	plain := func() []byte { return []byte(lockedList) }
	same := func(u string) string { return u }
	return map[string]struct {
		header http.Header
		body   func() []byte
		add    func(panelURL string) string
	}{
		"crypt link": {nil, plain, func(u string) string {
			l, err := linkkey.MakeLink(u, x.Recipient().String())
			if err != nil {
				t.Fatal(err)
			}
			return l
		}},
		"hide-settings header":   {http.Header{"Hide-Settings": {"1"}}, plain, same},
		"hide-settings in body":  {nil, func() []byte { return []byte("#hide-settings: 1\n" + lockedList) }, same},
		"encrypted body age1":    {nil, sealed(x.Recipient().String()), same},
		"encrypted body age1pq1": {nil, sealed(pq.Recipient().String()), same},
	}
}

func TestLockedSubscriptionNeverLeaksLinkOrServers(t *testing.T) {
	for name, tc := range lockedCases(t) {
		t.Run(name, func(t *testing.T) {
			panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for k, v := range tc.header {
					w.Header()[k] = v
				}
				w.Header().Set("Profile-Title", "Locked panel")
				w.Write(tc.body())
			}))
			defer panel.Close()
			panelURL := panel.URL + "/sub/TOKEN-ABC123"
			_, srv := newStoreAPI(t, nil)
			host := strings.TrimPrefix(panel.URL, "http://")
			secrets := []string{panelURL, host, "TOKEN-ABC123", "ABC123", "203.0.113.", ":443", `"port":443`, "Helsinki.example", "sni", "reality"}

			code, added := rawCall(t, srv, "POST", "/v1/subscriptions", `{"url":"`+tc.add(panelURL)+`"}`)
			if code != http.StatusCreated {
				t.Fatalf("add: %d %s", code, added)
			}
			noSecrets(t, "add", added, secrets...)
			if !strings.Contains(added, `"locked":true`) {
				t.Errorf("add: not marked locked: %s", added)
			}
			id := idOf(t, added)

			// Every answer that carries the subscription or its servers.
			for _, req := range [][3]string{
				{"GET", "/v1/subscriptions", ""},
				{"GET", "/v1/subscriptions/" + id, ""},
				{"POST", "/v1/subscriptions/" + id + "/refresh", ""},
				{"PATCH", "/v1/subscriptions/" + id, `{"name":"Mine"}`},
				{"GET", "/v1/selection", ""},
			} {
				code, body := rawCall(t, srv, req[0], req[1], req[2])
				if code != http.StatusOK {
					t.Errorf("%s %s: %d %s", req[0], req[1], code, body)
				}
				noSecrets(t, req[0]+" "+req[1], body, secrets...)
			}
			// The servers are still listed, by name.
			_, list := rawCall(t, srv, "GET", "/v1/subscriptions/"+id, "")
			if !strings.Contains(list, "Helsinki") || !strings.Contains(list, `"protocol"`) || !strings.Contains(list, "Mine") {
				t.Errorf("the list lost what it needs: %s", list)
			}

			// What would give them out answers 403.
			for _, req := range [][3]string{
				{"GET", "/v1/subscriptions/" + id + "/url", ""},
				{"PATCH", "/v1/subscriptions/" + id, `{"url":"https://other.example/sub/x"}`},
				{"PATCH", "/v1/subscriptions/" + id, `{"user_agent":"x"}`},
				{"PATCH", "/v1/subscriptions/" + id, `{"content":"` + hy2Link + `"}`},
			} {
				code, body := rawCall(t, srv, req[0], req[1], req[2])
				if code != http.StatusForbidden {
					t.Errorf("%s %s: %d, want 403", req[0], req[1], code)
				}
				noSecrets(t, req[0]+" "+req[1], body, secrets...)
				if !strings.Contains(body, "hidden") {
					t.Errorf("%s %s: no plain explanation: %s", req[0], req[1], body)
				}
			}

			// Connecting, renaming and deleting stay.
			var fp struct {
				Nodes []struct{ Fingerprint string }
			}
			callJSON(t, srv, "GET", "/v1/subscriptions/"+id, nil, &fp)
			if code, body := rawCall(t, srv, "POST", "/v1/connect", `{"subscription":"`+id+`","fingerprint":"`+fp.Nodes[1].Fingerprint+`"}`); code != http.StatusOK {
				t.Errorf("connect: %d %s", code, body)
			}
			code, status := rawCall(t, srv, "GET", "/v1/status", "")
			noSecrets(t, "status", status, secrets...)
			if code, _ := rawCall(t, srv, "DELETE", "/v1/subscriptions/"+id, ""); code != http.StatusNoContent {
				t.Errorf("delete: %d", code)
			}
		})
	}
}

func idOf(t *testing.T, body string) string {
	t.Helper()
	const k = `"id":"`
	i := strings.Index(body, k)
	if i < 0 {
		t.Fatalf("no id in %s", body)
	}
	rest := body[i+len(k):]
	return rest[:strings.Index(rest, `"`)]
}

// An ordinary subscription is as it was: the link, the servers' addresses
// and the actions are there.
func TestOpenSubscriptionIsUnchanged(t *testing.T) {
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(lockedList)) }))
	defer panel.Close()
	_, srv := newStoreAPI(t, nil)
	code, added := rawCall(t, srv, "POST", "/v1/subscriptions", `{"url":"`+panel.URL+`/sub/TOKEN-ABC123"}`)
	if code != http.StatusCreated || strings.Contains(added, `"locked"`) || !strings.Contains(added, "203.0.113.") {
		t.Fatalf("add: %d %s", code, added)
	}
	id := idOf(t, added)
	if code, body := rawCall(t, srv, "GET", "/v1/subscriptions/"+id+"/url", ""); code != http.StatusOK || !strings.Contains(body, "TOKEN-ABC123") {
		t.Errorf("url: %d %s", code, body)
	}
}

// A subscription locked by hide-settings opens again when the provider
// stops asking for it; one locked by a link or by encryption does not.
func TestHideSettingsIsRecomputedOnRefresh(t *testing.T) {
	hide := true
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hide {
			w.Header().Set("Hide-Settings", "true")
		}
		w.Write([]byte(lockedList))
	}))
	defer panel.Close()
	_, srv := newStoreAPI(t, nil)
	_, added := rawCall(t, srv, "POST", "/v1/subscriptions", `{"url":"`+panel.URL+`/sub/TOKEN-ABC123"}`)
	id := idOf(t, added)
	if code, _ := rawCall(t, srv, "GET", "/v1/subscriptions/"+id+"/url", ""); code != http.StatusForbidden {
		t.Errorf("url while hidden: %d", code)
	}
	hide = false
	rawCall(t, srv, "POST", "/v1/subscriptions/"+id+"/refresh", "")
	if code, _ := rawCall(t, srv, "GET", "/v1/subscriptions/"+id+"/url", ""); code != http.StatusOK {
		t.Errorf("url after hide-settings went: %d", code)
	}
}

func TestLastNodeLockedHidesTheServerAddress(t *testing.T) {
	cases := lockedCases(t)
	tc := cases["crypt link"]
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(tc.body()) }))
	defer panel.Close()
	h, srv := newStoreAPI(t, nil)
	_, added := rawCall(t, srv, "POST", "/v1/subscriptions", `{"url":"`+tc.add(panel.URL+"/sub/T")+`"}`)
	id := idOf(t, added)
	var fp struct {
		Nodes []struct{ Fingerprint string }
	}
	callJSON(t, srv, "GET", "/v1/subscriptions/"+id, nil, &fp)
	if h.svc.lastNodeLocked() {
		t.Error("locked before connecting")
	}
	rawCall(t, srv, "POST", "/v1/connect", `{"subscription":"`+id+`","fingerprint":"`+fp.Nodes[0].Fingerprint+`"}`)
	if !h.svc.lastNodeLocked() || !h.svc.subLocked(id) {
		t.Error("the connected server of a locked subscription is not locked")
	}
}

// The routing a panel sends with a locked subscription still applies, but
// the app sees only its counts: its rules may name the servers.
func TestLockedSubscriptionShowsNoProviderRules(t *testing.T) {
	body := fixtureBody(t)
	for _, hide := range []bool{false, true} {
		panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hide {
				w.Header().Set("Hide-Settings", "true")
			}
			w.Write([]byte(body))
		}))
		_, srv := newStoreAPI(t, nil)
		rawCall(t, srv, "POST", "/v1/subscriptions", `{"url":"`+panel.URL+`/sub/TOKEN-ABC123"}`)
		_, list := rawCall(t, srv, "GET", "/v1/subscriptions", "")
		panel.Close()
		if !strings.Contains(list, `"provider"`) {
			t.Fatalf("hide=%v: no provider routing in %s", hide, list)
		}
		shown := strings.Contains(list, "site.example")
		if hide && shown {
			t.Errorf("a locked subscription shows the panel's rules: %s", list)
		}
		if !hide && !shown {
			t.Errorf("an open subscription hides the panel's rules: %s", list)
		}
	}
}
