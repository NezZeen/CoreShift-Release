package service

import (
	"context"
	"encoding/json"
	"net/netip"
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

// An IPv6 server is said in brackets with its port («dial tcp [::1]:47391»)
// and «::1» is shorter than any text the mask keeps: neither the brackets,
// nor the port, nor a short address may stay.
func TestHideLockedIPv6Servers(t *testing.T) {
	h, srv, _ := addLocked(t)
	body := "#hide-settings: 1\\ntrojan://pw@[::1]:47391?sni=v6a.example.com#A\\ntrojan://pw@[2001:db8::5]:47392?sni=v6b.example.com#B"
	code, added := rawCall(t, srv, "POST", "/v1/subscriptions", `{"content":"`+body+`"}`)
	if code != http.StatusCreated {
		t.Fatalf("add: %d %s", code, added)
	}
	for _, line := range []string{
		"dial tcp [::1]:47391: connectex: No connection could be made",
		"tunneling request to tcp:www.example.com:80 via [::1]:47391",
		"dialing TCP to tcp:[2001:db8::5]:47392",
		"error: [2001:db8::5]:47392 connect error: dial tcp [2001:db8::5]:47392: i/o timeout",
		"the server 2001:db8::5 does not answer",
		"connect ::1 refused",
	} {
		got := h.svc.hideLocked(line)
		noSecrets(t, "line", got, "::1", "2001:db8", "47391", "47392", "[", "]")
		if !strings.Contains(got, lockedHidden) {
			t.Errorf("nothing hidden in %q: %q", line, got)
		}
	}
	// Another address that only holds «::1» is not cut in two.
	if got := h.svc.hideLocked("link-local fe80::1 is the gateway"); !strings.Contains(got, "fe80::1") {
		t.Errorf("an unrelated address was cut: %q", got)
	}
	if got := h.svc.hideLocked("via [::1]:47391"); strings.Contains(got, "47391") {
		t.Errorf("port stayed: %q", got)
	}
}

// A name that resolves into the tunnel's own range fails with the address in
// the error: it is a resolved address of a locked server like any other.
func TestResolvedAddressInTunnelRangeErrorIsHidden(t *testing.T) {
	h, srv, _ := addLocked(t)
	code, added := rawCall(t, srv, "POST", "/v1/subscriptions", `{"content":"#hide-settings: 1\ntrojan://pw@far.example.com:47393?sni=sni.example.com#F"}`)
	if code != http.StatusCreated {
		t.Fatalf("add: %d %s", code, added)
	}
	h.svc.cfg.lookup = func(context.Context, string, netip.AddrPort) (netip.Addr, error) {
		return netip.MustParseAddr("198.18.0.109"), nil
	}
	_, err := h.svc.serverAddr(context.Background(), "far.example.com")
	if err == nil {
		t.Fatal("no error for an address of the tunnel")
	}
	got := h.svc.hideLocked(err.Error())
	noSecrets(t, "the error", got, "198.18.0.109", "far.example.com")
}

// The certificate a server presents is checked against the SNI, and the
// error names what the certificate is valid for and the authority it could
// not trust: the server's own names, which the link need not carry.
func TestCertificateNamesOfLockedServerErrorsAreHidden(t *testing.T) {
	h, _, _ := addLocked(t)
	for _, line := range []string{
		"tls: failed to verify certificate: x509: certificate is valid for origin.example, www.origin.example, not " + lockedSNI,
		"connect error: x509: certificate is valid for 198.51.100.77, not " + lockedHost,
		`x509: certificate signed by unknown authority (possibly because of "x509: ECDSA verification failure" while trying to verify candidate authority certificate "Origin Root CA")`,
		`{"error":"x509: certificate is valid for origin.example, not x.example"}`,
		`{"error":"x509: certificate signed by unknown authority (possibly because of \"crypto/rsa: verification error\" while trying to verify candidate authority certificate \"Origin Root CA\")"}`,
	} {
		got := h.svc.hideLocked(line)
		noSecrets(t, "line", got, "origin.example", "198.51.100.77", "Origin Root CA", lockedSNI, lockedHost)
		if !strings.Contains(got, "x509: certificate") {
			t.Errorf("the reason went with the names: %q", got)
		}
		if strings.HasPrefix(line, "{") && !json.Valid([]byte(got)) {
			t.Errorf("a JSON text broke: %q", got)
		}
	}
}

func TestCertificateNamesStayWithoutLockedSubscriptions(t *testing.T) {
	h, _ := newStoreAPI(t, nil)
	line := "x509: certificate is valid for origin.example, not other.example"
	if got := h.svc.hideLocked(line); got != line {
		t.Errorf("an open journal changed: %q", got)
	}
}
