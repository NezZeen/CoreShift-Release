package linkkey

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"filippo.io/age"
)

const testURL = "https://panel.example/sub/TOKEN-0123456789"

// testKeys makes a key for the test and sets it as the build's.
func testKeys(t *testing.T) (classic, hybrid string) {
	t.Helper()
	x, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	pq, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	SetForTest(t, x.String()+","+pq.String())
	return x.Recipient().String(), pq.Recipient().String()
}

func TestBuildCarriesNoKey(t *testing.T) {
	// The test binary is built without -ldflags: a build has no key unless
	// the packaging scripts put one in.
	if identities != "" {
		t.Fatal("identities is not empty without the build flag")
	}
	if Available() {
		t.Error("Available without a key")
	}
	if _, err := DecryptLink(LinkPrefix + "AAAA"); !errors.Is(err, ErrNoKey) {
		t.Errorf("link without a key: %v", err)
	}
	if _, err := DecryptArmored([]byte(ArmorHeader+"\n"), 100); !errors.Is(err, ErrNoKey) {
		t.Errorf("armored body without a key: %v", err)
	}
}

func TestLinkRoundTrip(t *testing.T) {
	classic, hybrid := testKeys(t)
	for name, rc := range map[string]string{"x25519": classic, "hybrid": hybrid} {
		link, err := MakeLink(testURL, rc)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !IsLink(link) || strings.Contains(link, "panel.example") || strings.Contains(link, "TOKEN") {
			t.Errorf("%s: link %q shows the URL", name, link)
		}
		for _, l := range []string{link, "  " + link + "\n", link + "#Name", strings.ToUpper(link[:len(LinkPrefix)]) + link[len(LinkPrefix):]} {
			got, err := DecryptLink(l)
			if err != nil || got != testURL {
				t.Errorf("%s: decrypt %q = %q, %v", name, l[:30], got, err)
			}
		}
	}
	if !Available() {
		t.Error("not Available with a key")
	}
}

func TestLinkWrongKeyAndDamage(t *testing.T) {
	classic, _ := testKeys(t)
	link, _ := MakeLink(testURL, classic)
	// Another build's key.
	testKeys(t)
	if _, err := DecryptLink(link); !errors.Is(err, ErrWrongKey) {
		t.Errorf("link for another key: %v", err)
	}
	testKeys(t)
	for _, bad := range []string{LinkPrefix, LinkPrefix + "!!!", LinkPrefix + "AAAAAAAA", "https://x.example/"} {
		if _, err := DecryptLink(bad); err == nil {
			t.Errorf("%q decrypted", bad)
		}
	}
}

func TestLinkOfNonURLIsRefused(t *testing.T) {
	x, _ := age.GenerateX25519Identity()
	SetForTest(t, x.String())
	for _, plain := range []string{"not a url", "ftp://x.example/", "https://a.example/ b", "https://"} {
		ct, err := Encrypt([]byte(plain), x.Recipient().String(), false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecryptLink(LinkPrefix + base64.RawURLEncoding.EncodeToString(ct)); !errors.Is(err, ErrDamaged) {
			t.Errorf("%q: %v", plain, err)
		}
	}
	if _, err := MakeLink("ftp://x.example/", x.Recipient().String()); err == nil {
		t.Error("MakeLink took a non-HTTP URL")
	}
}

func TestArmoredBody(t *testing.T) {
	classic, hybrid := testKeys(t)
	for name, rc := range map[string]string{"age1": classic, "age1pq1": hybrid} {
		ct, err := Encrypt([]byte("vless://a@203.0.113.5:443#One\n"), rc, true)
		if err != nil {
			t.Fatal(err)
		}
		if !IsArmored(ct) || !IsArmored(append([]byte("\xef\xbb\xbf\n"), ct...)) {
			t.Fatalf("%s: not armored", name)
		}
		got, err := DecryptArmored(ct, 1<<20)
		if err != nil || string(got) != "vless://a@203.0.113.5:443#One\n" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if _, err := DecryptArmored(ct, 5); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: limit: %v", name, err)
		}
	}
	// Encrypted to a key this build lacks.
	other, _ := age.GenerateX25519Identity()
	ct, _ := Encrypt([]byte("x"), other.Recipient().String(), true)
	if _, err := DecryptArmored(ct, 100); !errors.Is(err, ErrWrongKey) {
		t.Errorf("foreign key: %v", err)
	}
	if IsArmored([]byte("vless://x@y:1")) {
		t.Error("a link list taken for armor")
	}
}

func TestBrokenBuildKeyIsReportedWithoutIt(t *testing.T) {
	SetForTest(t, "AGE-SECRET-KEY-1NOTAREALKEY")
	_, err := Identities()
	if err == nil || strings.Contains(err.Error(), "NOTAREALKEY") {
		t.Errorf("err = %v", err)
	}
}

// The secret identities are never in the repository: a build gets them from
// the owner's file (packaging/linkkey.ps1). Tests make theirs as they run.
func TestRepositoryHoldsNoSecretKey(t *testing.T) {
	// Assembled, so that this file does not match itself.
	secret := regexp.MustCompile("AGE-SECRET-" + "KEY-(PQ-)?1[0-9A-Z]{20,}")
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "VERSION")); err != nil {
		t.Skip("not inside the repository")
	}
	skip := map[string]bool{"node_modules": true, "build": true, "dist": true, "bin": true, "graphify-out": true, ".dart_tool": true}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if n := d.Name(); n != "." && (strings.HasPrefix(n, ".") || skip[n]) {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > 4<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err == nil && secret.Match(b) {
			t.Errorf("%s holds a secret age identity", p)
		}
		return nil
	})
}
