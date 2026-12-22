package core

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestAndroidCoresAcceptConfigs is TestCoresAcceptConfigs with the cores the
// APK carries, run on an Android device or emulator: the desktop binaries in
// testdata may be newer than those and take a config the phone's refuse
// (Xray 26.3.27 and the finalmask "lengths" of 26.10). Set ANDROID_CORES_SERIAL
// to the adb serial (emulator-5554) to run it; the cores come from
// testdata/bin/android-<abi> for the device's ABI, or from
// ANDROID_CORES_DIR. adb is taken from ADB, PATH or the Android SDK.
func TestAndroidCoresAcceptConfigs(t *testing.T) {
	serial := os.Getenv("ANDROID_CORES_SERIAL")
	if serial == "" {
		t.Skip("ANDROID_CORES_SERIAL not set")
	}
	adb := findADB(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(adb, append([]string{"-s", serial}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("adb %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}

	dir := os.Getenv("ANDROID_CORES_DIR")
	if dir == "" {
		abi := strings.TrimSpace(run("shell", "getprop", "ro.product.cpu.abi"))
		sub, ok := map[string]string{"x86_64": "android-x86_64", "arm64-v8a": "android-arm64", "armeabi-v7a": "android-arm"}[abi]
		if !ok {
			t.Skipf("no cores for ABI %q", abi)
		}
		dir = filepath.Join("..", "..", "testdata", "bin", sub)
	}
	libs := map[Kind]string{Xray: "libxray.so", SingBox: "libsingbox.so", Mihomo: "libmihomo.so"}

	const remote = "/data/local/tmp/coreshift-check"
	local := t.TempDir()
	run("shell", "rm", "-rf", remote, "&&", "mkdir", "-p", remote+"/bin")
	push := []string{"push"}
	for _, lib := range libs {
		push = append(push, filepath.Join(dir, lib))
	}
	run(append(push, remote+"/bin/")...)
	run("shell", "chmod", "755", remote+"/bin/*")
	defer exec.Command(adb, "-s", serial, "shell", "rm", "-rf", remote).Run()

	// Each core's version as the supervisor would pass it.
	versions := map[Kind]string{}
	for _, a := range Adapters() {
		out := run("shell", remote+"/bin/"+libs[a.Kind()], strings.Join(a.VersionArgs(), " "))
		if versions[a.Kind()] = ParseVersion(out); versions[a.Kind()] == "" {
			t.Fatalf("%s: no version in %q", a.Kind(), out)
		}
		t.Logf("%s %s", a.Kind(), versions[a.Kind()])
	}

	// Every config is written here and pushed at once; one script checks
	// them all on the device, each case's output between markers.
	type check struct {
		kind Kind
		name string
		cfg  []byte
	}
	var checks []check
	var script bytes.Buffer
	cases := filepath.Join(local, "cases")
	fx := fixturesWithEdits(t)
	names := make([]string, 0, len(fx))
	for name := range fx {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, a := range Adapters() {
		for _, name := range names {
			n := fx[name]
			if a.Supports(&n) != nil {
				continue
			}
			for _, v := range []struct {
				suffix string
				o      Options
			}{{"", Options{}}, {"+fragment", Options{Fragment: true}}, {"+auth", Options{Key: NewKey()}}} {
				v.o.Version = versions[a.Kind()]
				cfg, err := a.Render(&n, v.o)
				if err != nil {
					t.Fatalf("%s/%s%s: %v", a.Kind(), name, v.suffix, err)
				}
				id := len(checks)
				d := filepath.Join(cases, fmt.Sprint(id))
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(d, a.ConfigName()), cfg, 0o600); err != nil {
					t.Fatal(err)
				}
				checks = append(checks, check{a.Kind(), name + v.suffix, cfg})
				rd := path.Join(remote, "cases", fmt.Sprint(id))
				fmt.Fprintf(&script, "echo '##begin %d'\ncd %s && %s/bin/%s %s 2>&1; echo \"##end %d $?\"\n",
					id, rd, remote, libs[a.Kind()], strings.Join(a.CheckArgs(path.Join(rd, a.ConfigName()), rd), " "), id)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(local, "run.sh"), script.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	run("push", cases, remote+"/cases")
	run("push", filepath.Join(local, "run.sh"), remote+"/run.sh")
	out := run("shell", "sh", remote+"/run.sh")

	results := parseAndroidChecks(out)
	for id, c := range checks {
		t.Run(string(c.kind)+"/"+c.name, func(t *testing.T) {
			r, ok := results[id]
			if !ok {
				t.Fatalf("no result from the device")
			}
			if r.code != "0" {
				t.Fatalf("check failed (exit %s):\n%s\nconfig:\n%s", r.code, r.out, c.cfg)
			}
			for _, line := range strings.Split(r.out, "\n") {
				if strings.Contains(strings.ToLower(line), "deprecat") && !xrayFeatureNotice.MatchString(line) {
					t.Errorf("deprecation warning:\n%s", line)
				}
			}
		})
	}
}

type androidCheck struct{ out, code string }

// parseAndroidChecks splits the script's output into each case's lines and
// exit code.
func parseAndroidChecks(out string) map[int]androidCheck {
	res := map[int]androidCheck{}
	id := -1
	var buf strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		var n int
		var code string
		switch {
		case strings.HasPrefix(line, "##begin "):
			fmt.Sscan(strings.TrimPrefix(line, "##begin "), &id)
			buf.Reset()
		case strings.HasPrefix(line, "##end "):
			if _, err := fmt.Sscan(strings.TrimPrefix(line, "##end "), &n, &code); err == nil && n == id {
				res[id] = androidCheck{buf.String(), code}
			}
			id = -1
		case id >= 0:
			buf.WriteString(line + "\n")
		}
	}
	return res
}

func findADB(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("ADB"); p != "" {
		return p
	}
	if p, err := exec.LookPath("adb"); err == nil {
		return p
	}
	for _, root := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Android", "Sdk")} {
		if root == "" {
			continue
		}
		for _, name := range []string{"adb.exe", "adb"} {
			p := filepath.Join(root, "platform-tools", name)
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	t.Skip("adb not found: set ADB")
	return ""
}
