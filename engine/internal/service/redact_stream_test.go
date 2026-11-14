package service

import (
	"strings"
	"testing"
	"time"
)

// The secrets the cores print reach no reader of the event stream: the
// app's journal, a client of the API, the service's log file.
func TestStreamHidesSecrets(t *testing.T) {
	h := newHarness(t, nil)
	for _, l := range []struct{ src, line string }{
		{"sing-box", "+0300 2026-11-13 10:00:01 ERROR [123 1.2s] outbound/vless[proxy]: fetch https://panel.example.com/api/sub/AbCdEfTOKEN123456?hwid=XYZ failed"},
		{"sing-box", "+0300 2026-11-13 10:00:02 ERROR parse vless://11111111-2222-3333-4444-555555555555@203.0.113.9:443?security=reality&pbk=PUBKEYabc&sid=0a1b#My%20Server"},
		{"mihomo", `time="2026-11-13T10:00:03.1+03:00" level=warning msg="[TCP] dial proxy 192.168.1.5:51234 --> secret-forum.example:443 error: trojan password=SuperSecretPass123 rejected"`},
		{"xray", "2026/11/13 10:00:04 [Error] ss://YWVzLTI1Ni1nY206c2VjcmV0UGFzcw@198.51.100.7:8388 failed: i/o timeout"},
	} {
		h.svc.Log(l.src, l.line)
	}
	h.svc.fail(errString("xray exited (exit status 1): Failed to start: vless://11111111-2222-3333-4444-555555555555@1.2.3.4:443"))
	time.Sleep(50 * time.Millisecond)
	ch, unsub := h.svc.Subscribe(true)
	defer unsub()
	var all []string
	for done := false; !done; {
		select {
		case e := <-ch:
			all = append(all, e.Line+" "+e.Error)
		default:
			done = true
		}
	}
	text := strings.Join(all, "\n")
	for _, secret := range []string{"AbCdEfTOKEN123456", "11111111-2222-3333-4444-555555555555", "SuperSecretPass123", "YWVzLTI1Ni1nY206c2VjcmV0UGFzcw", "PUBKEYabc"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q reached the stream:\n%s", secret, text)
		}
	}
	for _, kept := range []string{"panel.example.com", "203.0.113.9:443", "198.51.100.7:8388", "1.2.3.4:443"} {
		if !strings.Contains(text, kept) {
			t.Errorf("%q, the server, is gone:\n%s", kept, text)
		}
	}
	if st := h.svc.Status(); strings.Contains(st.Error, "11111111-2222") {
		t.Errorf("status error keeps the UUID: %s", st.Error)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// A line of 64 KB is cut to maxLine with a note of what was left out.
func TestLongLineClipped(t *testing.T) {
	long := "ERROR " + strings.Repeat("я", 32<<10)
	got := clip(long)
	if len(got) > maxLine+32 || !strings.HasSuffix(got, " B)") || !strings.HasPrefix(got, "ERROR яя") {
		t.Fatalf("clip: %d bytes, ends %q", len(got), got[len(got)-20:])
	}
	if clip("short") != "short" {
		t.Fatal("a short line changed")
	}
}
