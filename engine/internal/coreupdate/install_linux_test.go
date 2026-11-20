package coreupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"coreshift/engine/internal/core"
)

// The Linux releases come as the projects publish them: Xray a zip,
// sing-box a tar.gz, mihomo a single gzipped file. The Windows zip is
// tested in coreupdate_test.go.

type entry struct {
	name string
	body []byte
	link string // a symbolic link to this, in a tar
}

func zipOf(es ...entry) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range es {
		w, _ := zw.Create(e.name)
		_, _ = w.Write(e.body)
	}
	zw.Close()
	return buf.Bytes()
}

func tarGzOf(es ...entry) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range es {
		if e.link != "" {
			_ = tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: tar.TypeSymlink, Linkname: e.link, Mode: 0o777})
			continue
		}
		_ = tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(e.body))})
		_, _ = tw.Write(e.body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func gzOf(b []byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write(b)
	gz.Close()
	return buf.Bytes()
}

// linuxRelease serves archive as k's v9.9.9 release and returns it.
func linuxRelease(t *testing.T, k core.Kind, archive func(asset string) []byte) Release {
	t.Helper()
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("the Linux releases")
	}
	asset, err := assetName(k, "v9.9.9", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	newFakeGitHubWith(t, asset, archive(asset))
	rel, err := Latest(context.Background(), http.DefaultClient, k)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

func TestInstallLinuxReleases(t *testing.T) {
	src := t.TempDir()
	newBin, _ := os.ReadFile(buildFake(t, src, "fake", "9.9.9"))
	for _, tc := range []struct {
		kind    core.Kind
		name    string
		archive func(asset string) []byte
	}{
		{core.Xray, "xray", func(string) []byte {
			// The zip holds the lists and the licence beside the core.
			return zipOf(entry{name: "LICENSE", body: []byte("l")}, entry{name: "geoip.dat", body: []byte("g")}, entry{name: "xray", body: newBin})
		}},
		{core.SingBox, "sing-box", func(asset string) []byte {
			dir := strings.TrimSuffix(asset, ".tar.gz") + "/"
			return tarGzOf(entry{name: dir}, entry{name: dir + "LICENSE", body: []byte("l")}, entry{name: dir + "sing-box", body: newBin})
		}},
		{core.Mihomo, "mihomo", func(string) []byte { return gzOf(newBin) }},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			rel := linuxRelease(t, tc.kind, tc.archive)
			cores := t.TempDir()
			bin := buildFake(t, cores, tc.name, "1.0.0")
			v, err := Install(context.Background(), http.DefaultClient, rel, bin)
			if err != nil || v != "9.9.9" {
				t.Fatalf("Install = %q, %v", v, err)
			}
			if got, _ := core.Version(context.Background(), tc.kind, bin); got != "9.9.9" {
				t.Errorf("installed version = %q", got)
			}
			// Only the core is installed: the lists and the licence stay out.
			left, _ := os.ReadDir(cores)
			var names []string
			for _, e := range left {
				names = append(names, e.Name())
			}
			if strings.Join(names, ",") != tc.name+","+tc.name+".old" {
				t.Errorf("in the folder: %v", names)
			}
			if fi, _ := os.Stat(bin); fi.Mode()&0o100 == 0 {
				t.Errorf("installed without the executable bit: %v", fi.Mode())
			}
		})
	}
}

// What a release holds is never written outside the core's folder, nor
// over anything but the core: names that climb out of the archive, a link
// where the core should be, a core that does not start.
func TestInstallLinuxRefusesHostileArchives(t *testing.T) {
	src := t.TempDir()
	newBin, _ := os.ReadFile(buildFake(t, src, "fake", "9.9.9"))
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	for _, tc := range []struct {
		name    string
		kind    core.Kind
		bin     string
		archive func(asset string) []byte
		wantErr string
	}{
		{"a zip whose core climbs out of the folder", core.Xray, "xray", func(string) []byte {
			return zipOf(entry{name: "../../" + filepath.Base(outside) + "/victim", body: []byte("x")}, entry{name: "../xray", body: newBin})
		}, ""},
		{"a tar.gz whose core is a link to elsewhere", core.SingBox, "sing-box", func(asset string) []byte {
			return tarGzOf(entry{name: "d/sing-box", link: victim})
		}, "no executable"},
		{"a tar.gz with names that climb out", core.SingBox, "sing-box", func(asset string) []byte {
			return tarGzOf(entry{name: "../../victim", body: []byte("x")}, entry{name: "../sing-box", body: newBin})
		}, ""},
		{"a gz that is not a program", core.Mihomo, "mihomo", func(string) []byte { return gzOf([]byte("#!/bin/sh\nexit 3\n")) }, "kept the old one"},
		{"a gz that is not gzip", core.Mihomo, "mihomo", func(string) []byte { return []byte("plain bytes") }, "unpack"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(victim, []byte("untouched"), 0o644); err != nil {
				t.Fatal(err)
			}
			rel := linuxRelease(t, tc.kind, tc.archive)
			cores := t.TempDir()
			bin := buildFake(t, cores, tc.bin, "1.0.0")
			v, err := Install(context.Background(), http.DefaultClient, rel, bin)
			switch {
			case tc.wantErr == "" && err != nil:
				// Taken by its base name only: the core lands in its folder.
				t.Fatalf("Install = %v", err)
			case tc.wantErr == "" && v != "9.9.9":
				t.Fatalf("version = %q", v)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("Install = %q, %v; want an error with %q", v, err, tc.wantErr)
			}
			if b, _ := os.ReadFile(victim); string(b) != "untouched" {
				t.Errorf("a file outside the folder was written: %q", b)
			}
			if tc.wantErr != "" {
				if got, _ := core.Version(context.Background(), tc.kind, bin); got != "1.0.0" {
					t.Errorf("the old core is gone: %q", got)
				}
				if fi, err := os.Lstat(bin); err != nil || fi.Mode()&os.ModeSymlink != 0 {
					t.Errorf("the core is now %v, %v", fi.Mode(), err)
				}
			}
			for _, e := range func() []os.DirEntry { l, _ := os.ReadDir(filepath.Dir(cores)); return l }() {
				if e.Name() == "victim" {
					t.Errorf("written beside the folder: %s", e.Name())
				}
			}
		})
	}
}

// A new version that the check refuses (a config the old one took) is put
// back: the old core stays, and the error says so.
func TestInstallCheckedPutsBackARefusedVersion(t *testing.T) {
	src := t.TempDir()
	newBin, _ := os.ReadFile(buildFake(t, src, "fake", "9.9.9"))
	rel := linuxRelease(t, core.Mihomo, func(string) []byte { return gzOf(newBin) })
	cores := t.TempDir()
	bin := buildFake(t, cores, "mihomo", "1.0.0")
	checked := ""
	_, err := InstallChecked(context.Background(), http.DefaultClient, rel, bin, func() error {
		checked, _ = core.Version(context.Background(), core.Mihomo, bin)
		return errors.New("vless|tcp|reality: unknown field")
	})
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Version != "9.9.9" || !strings.Contains(err.Error(), "kept the old one") {
		t.Fatalf("err = %v", err)
	}
	if checked != "9.9.9" {
		t.Errorf("the check ran on %q, not the new version", checked)
	}
	if v, _ := core.Version(context.Background(), core.Mihomo, bin); v != "1.0.0" {
		t.Errorf("after the refusal: %q", v)
	}
	// Passed, it stays.
	if v, err := InstallChecked(context.Background(), http.DefaultClient, rel, bin, func() error { return nil }); err != nil || v != "9.9.9" {
		t.Fatalf("InstallChecked = %q, %v", v, err)
	}
}
