package service

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/store"
)

// fakeXray writes a stand-in for Xray at bin: it says its version, and as
// "run -test" refuses a config holding refuse ("" takes everything).
func fakeXray(t *testing.T, bin, version, refuse string) {
	t.Helper()
	script := `#!/bin/sh
if [ "$1" = version ]; then echo "Xray ` + version + ` (Xray, Penetrates Everything.)"; exit 0; fi
refuse='` + refuse + `'
if [ -n "$refuse" ] && grep -q "$refuse" "$4"; then echo "Failed to start: unknown field $refuse"; exit 23; fi
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A new version of a core must take the configs of the user's servers the
// installed one takes: the check made before the update holds one of each
// kind, and refuses a new version that refuses any of them.
func TestCoreUpdateIsCheckedWithTheUsersServers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in core is a shell script")
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "store.json"), store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, func(c *Config) { c.Store = st })
	links := []string{
		realityLink,
		"vless://5f0d7c0e-3b7a-4a59-9a59-6d4f3c1b2a11@203.0.113.8:443?security=reality&pbk=jt2isneiTKPQOfk9z9ycRmUH03SGjFGEc2GlnB9r_DM&sni=www.example.com&fp=chrome&sid=ab&type=tcp&flow=xtls-rprx-vision#Reality%202",
		trojanLink,
		"trojan://pw@203.0.113.9:443?sni=t.example.com#Trojan%202",
	}
	if _, err := st.Add(context.Background(), store.AddRequest{Content: strings.Join(links, "\n")}); err != nil {
		t.Fatal(err)
	}
	samples := h.svc.coreSamples(core.Xray)
	if len(samples) != 2 {
		t.Fatalf("%d samples, want one of each kind (REALITY, Trojan)", len(samples))
	}

	bin := filepath.Join(t.TempDir(), "xray")
	fakeXray(t, bin, "26.1.1", "")
	verify := h.svc.coreUpdateCheck(context.Background(), core.Xray, bin)
	if verify == nil {
		t.Fatal("nothing to check with")
	}
	// The new version, in place: it refuses REALITY's config.
	fakeXray(t, bin, "26.2.1", `"reality"`)
	if err := verify(); err == nil || !strings.Contains(err.Error(), "reality") {
		t.Errorf("a version refusing REALITY passed: %v", err)
	}
	// One that takes them all passes.
	fakeXray(t, bin, "26.2.1", "")
	if err := verify(); err != nil {
		t.Errorf("a good version refused: %v", err)
	}

	// A config the installed version refuses too is no test of the new
	// one: only what it takes is checked.
	fakeXray(t, bin, "26.1.1", `"trojan"`)
	verify = h.svc.coreUpdateCheck(context.Background(), core.Xray, bin)
	fakeXray(t, bin, "26.2.1", `"trojan"`)
	if verify == nil || verify() != nil {
		t.Error("held against the new version what the old one refused as well")
	}
	if left, _ := os.ReadDir(h.svc.coreCheckDir()); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
