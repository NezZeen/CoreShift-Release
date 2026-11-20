package service

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeSecurity is dirSecurity over a real folder: the paths in untrusted
// belong to another user until reclaimed, a path in broken cannot be read.
type fakeSecurity struct {
	untrusted map[string]bool
	broken    map[string]bool
	locked    []string
	reclaimed []string
	lockErr   error
}

func (f *fakeSecurity) trusted(path string) (bool, error) {
	if f.broken[path] {
		return false, errors.New("access denied")
	}
	return !f.untrusted[path], nil
}

func (f *fakeSecurity) lock(dir string) error {
	if f.lockErr != nil {
		return f.lockErr
	}
	f.locked = append(f.locked, dir)
	return nil
}

func (f *fakeSecurity) reclaim(path string) error {
	f.reclaimed = append(f.reclaimed, path)
	delete(f.untrusted, path)
	delete(f.broken, path)
	return nil
}

func (f *fakeSecurity) isLink(fi fs.FileInfo) bool { return fi.Mode()&fs.ModeSymlink != 0 }

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// A link or a file where the data directory goes is removed, not followed:
// the service would write its files wherever the link led.
func TestSecureDataDirRemovesWhatStandsInItsPlace(t *testing.T) {
	for _, kind := range []string{"link", "file"} {
		t.Run(kind, func(t *testing.T) {
			base := t.TempDir()
			elsewhere := filepath.Join(base, "elsewhere")
			write(t, filepath.Join(elsewhere, "keep"), "theirs")
			root := filepath.Join(base, "CoreShift")
			if kind == "link" {
				if err := os.Symlink(elsewhere, root); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, root, "not a directory")
			}
			sec := &fakeSecurity{}
			notes, err := secureDataDir(root, sec)
			if err != nil {
				t.Fatal(err)
			}
			fi, err := os.Lstat(root)
			if err != nil || !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
				t.Fatalf("root is %v, %v", fi, err)
			}
			if !slices.Equal(sec.locked, []string{root}) {
				t.Errorf("locked %v", sec.locked)
			}
			if b, _ := os.ReadFile(filepath.Join(elsewhere, "keep")); string(b) != "theirs" {
				t.Error("what the link led to was touched")
			}
			if len(notes) != 1 || !strings.Contains(notes[0], "removed "+root) {
				t.Errorf("notes %q", notes)
			}
		})
	}
}

func TestSecureDataDirTakesBackTheContent(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "CoreShift")
	outside := filepath.Join(base, "outside")
	write(t, filepath.Join(outside, "secret"), "theirs")

	// Regenerable: work is the service's own and stays; Rules (any case)
	// has a file of another user, updates a link, tun is a link itself:
	// all three go.
	write(t, filepath.Join(root, "work", "xray.json"), "{}")
	write(t, filepath.Join(root, "Rules", "geosite-ru.srs"), "x")
	write(t, filepath.Join(root, "Rules", "planted.srs"), "x")
	write(t, filepath.Join(root, "updates", "ok"), "x")
	if err := os.Symlink(outside, filepath.Join(root, "updates", "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "tun")); err != nil {
		t.Fatal(err)
	}
	// The rest is kept, given back: settings of another owner, a folder
	// that cannot be read, a link inside the journal's folder.
	write(t, filepath.Join(root, "settings.json"), "{}")
	write(t, filepath.Join(root, "logs", "service.log"), "x")
	write(t, filepath.Join(root, "logs", "old", "a.log"), "x")
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "logs", "secret")); err != nil {
		t.Fatal(err)
	}

	sec := &fakeSecurity{
		untrusted: map[string]bool{
			filepath.Join(root, "Rules", "planted.srs"): true,
			filepath.Join(root, "settings.json"):        true,
			filepath.Join(root, "logs", "old", "a.log"): true,
		},
		broken: map[string]bool{filepath.Join(root, "logs"): true},
	}
	notes, err := secureDataDir(root, sec)
	if err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]bool{
		filepath.Join(root, "work", "xray.json"):    true,
		filepath.Join(root, "Rules"):                false,
		filepath.Join(root, "updates"):              false,
		filepath.Join(root, "tun"):                  false,
		filepath.Join(root, "settings.json"):        true,
		filepath.Join(root, "logs", "service.log"):  true,
		filepath.Join(root, "logs", "old", "a.log"): true,
		filepath.Join(root, "logs", "secret"):       false,
	} {
		if exists(path) != want {
			t.Errorf("%s exists: %v, want %v", path, exists(path), want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "secret")); string(b) != "theirs" {
		t.Error("a file outside, behind a link, was touched")
	}
	for _, p := range []string{
		filepath.Join(root, "settings.json"),
		filepath.Join(root, "logs"),
		filepath.Join(root, "logs", "old", "a.log"),
	} {
		if !slices.Contains(sec.reclaimed, p) {
			t.Errorf("%s not taken back: %v", p, sec.reclaimed)
		}
	}
	// The removed Rules was taken back before it was removed.
	if !slices.Contains(sec.reclaimed, filepath.Join(root, "Rules", "planted.srs")) {
		t.Errorf("Rules removed without taking it back: %v", sec.reclaimed)
	}
	if slices.Contains(sec.reclaimed, filepath.Join(root, "work", "xray.json")) {
		t.Error("the service's own file was taken back")
	}
	all := strings.Join(notes, "\n")
	for _, want := range []string{"removed " + filepath.Join(root, "Rules"), "removed the link " + filepath.Join(root, "logs", "secret"), "took back " + filepath.Join(root, "settings.json")} {
		if !strings.Contains(all, want) {
			t.Errorf("notes lack %q:\n%s", want, all)
		}
	}

	// A second run finds nothing to do.
	sec2 := &fakeSecurity{}
	if notes, err := secureDataDir(root, sec2); err != nil || len(notes) != 0 || len(sec2.reclaimed) != 0 {
		t.Errorf("second run: %q, %v, reclaimed %v", notes, err, sec2.reclaimed)
	}
}

// When the directory cannot be closed nothing in it is touched: whatever
// was removed or taken back could be put back by its owner meanwhile.
func TestSecureDataDirStopsWhenItCannotLock(t *testing.T) {
	root := filepath.Join(t.TempDir(), "CoreShift")
	write(t, filepath.Join(root, "rules", "planted.srs"), "x")
	sec := &fakeSecurity{lockErr: errors.New("denied"), untrusted: map[string]bool{filepath.Join(root, "rules", "planted.srs"): true}}
	if _, err := secureDataDir(root, sec); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("err = %v", err)
	}
	if !exists(filepath.Join(root, "rules", "planted.srs")) || len(sec.reclaimed) != 0 {
		t.Error("touched the content of a directory it could not close")
	}
}
