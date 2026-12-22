package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"coreshift/engine/internal/node"
)

// TestCoresAcceptConfigs validates every fixture a core claims to support
// with the real binary, plain and with Fragment. Point the variables at the
// executables to run it:
//
//	XRAY_BIN, SINGBOX_BIN, MIHOMO_BIN
//
// sing-box checks strictly. Xray and mihomo reject unknown protocols and bad
// keys but ignore unknown fields (mihomo even unknown "network" values), so
// for them this proves the structure, not every option.
func TestCoresAcceptConfigs(t *testing.T) {
	bins := map[Kind]string{
		Xray:    os.Getenv("XRAY_BIN"),
		SingBox: os.Getenv("SINGBOX_BIN"),
		Mihomo:  os.Getenv("MIHOMO_BIN"),
	}
	fx := fixturesWithEdits(t)
	names := make([]string, 0, len(fx))
	for name := range fx {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, a := range Adapters() {
		bin := bins[a.Kind()]
		t.Run(string(a.Kind()), func(t *testing.T) {
			if bin == "" {
				t.Skipf("binary not set")
			}
			for _, name := range names {
				n := fx[name]
				if a.Supports(&n) != nil {
					continue
				}
				t.Run(name, func(t *testing.T) { checkConfig(t, a, bin, n, Options{}) })
				t.Run(name+"+fragment", func(t *testing.T) { checkConfig(t, a, bin, n, Options{Fragment: true}) })
				t.Run(name+"+auth", func(t *testing.T) { checkConfig(t, a, bin, n, Options{Key: NewKey()}) })
			}
		})
	}
}

// checkConfig has the core itself validate its configuration for n.
// xrayFeatureNotice is Xray's notice about a protocol or a transport.
var xrayFeatureNotice = regexp.MustCompile(`The feature (VMess|Trojan|Shadowsocks|WebSocket transport|gRPC transport|HTTPUpgrade transport|mKCP transport) \(`)

func checkConfig(t *testing.T, a Adapter, bin string, n node.Node, o Options) {
	// The config in the form this core takes, as the supervisor writes it.
	o.Version, _ = Version(context.Background(), a.Kind(), bin)
	dir := t.TempDir()
	cfg, err := a.Render(&n, o)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, a.ConfigName())
	if err := os.WriteFile(path, cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, a.CheckArgs(path, dir)...).CombinedOutput()
	if err != nil {
		t.Fatalf("check failed: %v\n%s\nconfig:\n%s", err, out, cfg)
	}
	for _, line := range strings.Split(string(out), "\n") {
		// Xray names the protocols and transports it means to drop
		// ("The feature VMess … is deprecated"): the server's choice, not
		// the config's. Anything else deprecated is for CoreShift to move.
		if strings.Contains(strings.ToLower(line), "deprecat") && !xrayFeatureNotice.MatchString(line) {
			t.Errorf("deprecation warning:\n%s", line)
		}
	}
}
