package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/service"
)

// Without «Подробно» the service's log keeps no line that names a site
// opened: of the TUN layer's and the cores' output only the warnings and
// errors, the sites in them hidden but the server's.
func TestServiceLogKeepsNoBrowsing(t *testing.T) {
	now := time.Date(2026, 11, 13, 18, 22, 2, 0, time.FixedZone("MSK", 3*3600))
	evs := []service.Event{
		{Kind: "log", Source: "tun", Line: "INFO [999 0ms] inbound/tun[tun-in]: inbound connection to private-clinic.example:443", Time: now},
		{Kind: "log", Source: "tun", Line: "ERROR [1000 2.0s] connection: open connection to my-bank.example.ru:443 using outbound/socks[proxy]: dial tcp vpn.example.net:443: i/o timeout", Time: now},
		{Kind: "log", Source: "xray", Line: "INFO accepted tcp:secret-forum.example:443", Time: now},
	}
	var b bytes.Buffer
	for _, e := range evs {
		printServiceEvent(&b, e, false, "vpn.example.net")
	}
	out := b.String()
	for _, site := range []string{"private-clinic", "my-bank", "secret-forum"} {
		if strings.Contains(out, site) {
			t.Errorf("%s in the log:\n%s", site, out)
		}
	}
	if !strings.Contains(out, "2026-11-13T18:22:02+03:00  tun      | ERROR") || !strings.Contains(out, "vpn.example.net:443") {
		t.Errorf("the error, its date and the server are not there:\n%s", out)
	}
	b.Reset()
	for _, e := range evs {
		printServiceEvent(&b, e, true)
	}
	if !strings.Contains(b.String(), "private-clinic.example") {
		t.Errorf("«Подробно» keeps every line:\n%s", b.String())
	}
}

// A repeats line is in English in the log, as the cores' output is.
func TestServiceLogRepeatsInEnglish(t *testing.T) {
	m := msg.New("log.repeats", "line", msg.Raw("ERROR dial tcp <адрес>: i/o timeout"), "n", 3, "period", msg.New("time.sec", "n", 30))
	var b bytes.Buffer
	printServiceEvent(&b, service.Event{Kind: "log", Source: "tun", Line: m.String(), Code: m.Code, Args: m.Args, Time: time.Now()}, false)
	if !strings.Contains(b.String(), "ERROR dial tcp <address>: i/o timeout — 3 more times in 30 s") {
		t.Errorf("got %q", b.String())
	}
}

// The log moves on to a new file at its size, keeping logKeep old ones,
// and what goes in has no secrets.
func TestLogFileRotatesBySize(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "coreshiftd.log")
	lf, err := openLogFile(p, 3, 4<<10)
	if err != nil {
		t.Fatal(err)
	}
	w := redactWriter{lf}
	for i := range 200 {
		fmt.Fprintf(w, "line %03d password=SuperSecretPass123 %s\n", i, strings.Repeat("x", 60))
	}
	lf.Close()
	for _, name := range []string{"coreshiftd.log", "coreshiftd.log.1", "coreshiftd.log.2", "coreshiftd.log.3"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(b) > 4<<10 {
			t.Errorf("%s is %d bytes", name, len(b))
		}
		if strings.Contains(string(b), "SuperSecret") {
			t.Errorf("%s keeps the password", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "coreshiftd.log.4")); err == nil {
		t.Error("more than 3 old copies")
	}
	last, _ := os.ReadFile(p)
	if !strings.Contains(string(last), "line 199") {
		t.Errorf("the newest lines are not in the log: %q", last)
	}
}

// A rotation whose new file cannot be made (a full disk, a folder gone
// read-only) lost the log for the rest of the run, weeks on Linux: the next
// lines try again.
func TestLogFileWritesAgainAfterAFailedRotation(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "coreshiftd.log")
	lf, err := openLogFile(p, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	fmt.Fprintln(lf, strings.Repeat("a", 80))
	// Neither a new file nor the old one can be opened.
	if err := os.Chmod(p, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := fmt.Fprintln(lf, strings.Repeat("b", 80)); err == nil {
		t.Fatal("a rotation into a read-only folder went through")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintln(lf, "back"); err != nil {
		t.Fatalf("the log stays shut once the folder can be written again: %v", err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "back") {
		t.Errorf("log after the failure: %q", b)
	}
	lf.Close()
	if _, err := fmt.Fprintln(lf, "after close"); err == nil {
		t.Error("a closed log is written to")
	}
}
