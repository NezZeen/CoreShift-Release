package service

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	lockedHost = "203.0.113.5"
	lockedSNI  = "t.example.com"
)

// addLocked adds a locked subscription (a crypt link) holding trojanLink
// and hy2Link.
func addLocked(t *testing.T) (*harness, *httptest.Server, string) {
	t.Helper()
	tc := lockedCases(t)["crypt link"]
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(tc.body()) }))
	t.Cleanup(panel.Close)
	h, srv := newStoreAPI(t, nil)
	_, added := rawCall(t, srv, "POST", "/v1/subscriptions", `{"url":"`+tc.add(panel.URL+"/sub/T")+`"}`)
	return h, srv, idOf(t, added)
}

func TestLockedAddressesAreHiddenInEverythingHandedOut(t *testing.T) {
	h, srv, _ := addLocked(t)
	bad := []string{lockedHost, lockedSNI, "203.0.113.10", "h.example.com"}

	// The failure of a connection to a server that cannot be reached.
	h.svc.fail(errors.New("dial tcp " + lockedHost + ":443: connect: connection refused (sni " + lockedSNI + ")"))
	st := h.svc.Status()
	noSecrets(t, "status error", st.Error, append(bad, "<hidden>:443", ":443")...)
	if !strings.Contains(st.Error, "connection refused") {
		t.Errorf("the reason went with the address: %q", st.Error)
	}
	code, body := rawCall(t, srv, "GET", "/v1/status", "")
	if code != http.StatusOK {
		t.Fatalf("status: %d", code)
	}
	noSecrets(t, "GET /v1/status", body, bad...)

	// The lines of a core, replayed to a late reader of the stream and the
	// journal.
	h.svc.hub.publish(Event{Kind: "log", Source: "sing-box", Line: "ERROR outbound/trojan[0]: dial tcp " + lockedHost + ":443: i/o timeout, server_name=" + lockedSNI})
	h.svc.hub.publish(Event{Kind: "core", Error: "connect to h.example.com:443 failed"})
	ch, stop := h.svc.Subscribe(true)
	defer stop()
	var seen int
	for drained := false; !drained; {
		select {
		case e := <-ch:
			seen++
			noSecrets(t, "event "+e.Kind, e.Line+"\n"+e.Error, bad...)
		case <-time.After(100 * time.Millisecond):
			drained = true
		}
	}
	if seen == 0 {
		t.Fatal("no events replayed")
	}
}

func TestLockedErrorOfARequestIsHidden(t *testing.T) {
	h, srv, id := addLocked(t)
	var fp struct {
		Nodes []struct{ Fingerprint string }
	}
	callJSON(t, srv, "GET", "/v1/subscriptions/"+id, nil, &fp)
	if len(fp.Nodes) == 0 {
		t.Fatal("no servers")
	}
	// A connect to a server nothing answers at: whatever the failure's text
	// says, the address is not in it.
	code, body := rawCall(t, srv, "POST", "/v1/connect", `{"subscription":"`+id+`","fingerprint":"`+fp.Nodes[0].Fingerprint+`"}`)
	t.Logf("connect: %d", code)
	noSecrets(t, "POST /v1/connect", body, lockedHost, lockedSNI, "203.0.113.10")
	noSecrets(t, "status", h.svc.Status().Error, lockedHost, lockedSNI, "203.0.113.10")
}

func TestHideLockedLeavesOpenSubscriptionsAlone(t *testing.T) {
	h, srv, _ := addLocked(t)
	// A subscription that is not locked, with a server of its own, and one
	// server shared with the locked one: both stay readable in the journal.
	open := "trojan://pw@198.51.100.7:443?sni=o.example.com#Open\ntrojan://pw@" + lockedHost + ":443?sni=t.example.com#Shared"
	rawCall(t, srv, "POST", "/v1/subscriptions", `{"content":"`+strings.ReplaceAll(open, "\n", `\n`)+`"}`)
	line := "dial tcp 198.51.100.7:443 and " + lockedHost + ":443 and 203.0.113.10"
	got := h.svc.hideLocked(line)
	if !strings.Contains(got, "198.51.100.7") {
		t.Errorf("an open server was hidden: %q", got)
	}
	if !strings.Contains(got, lockedHost) {
		t.Errorf("a server the open subscription has too was hidden: %q", got)
	}
	if strings.Contains(got, "203.0.113.10") {
		t.Errorf("a locked server stayed: %q", got)
	}
	if h.svc.hideLocked("plain text of a journal") != "plain text of a journal" {
		t.Error("an ordinary line changed")
	}
}
