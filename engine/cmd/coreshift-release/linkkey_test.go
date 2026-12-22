package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"coreshift/engine/internal/linkkey"
)

// The owner's commands, on a key made in a temporary folder: init prints
// only public recipients and keeps the file it made; crypt-link makes links
// that a build with that key opens.
func TestLinkkeyInitAndCryptLink(t *testing.T) {
	dir := t.TempDir()
	idFile := filepath.Join(dir, "id.txt")
	recFile := filepath.Join(dir, "rec.txt")

	rc, err := initIdentities(idFile)
	if err != nil || len(rc) != 2 || !strings.HasPrefix(rc[0], "age1") || !strings.HasPrefix(rc[1], "age1pq1") {
		t.Fatalf("recipients = %v, %v", rc, err)
	}
	for _, r := range rc {
		if strings.Contains(r, "SECRET") {
			t.Errorf("a secret in the output: %q", r)
		}
	}
	// A second run keeps the key and tells the same public keys.
	before, _ := os.ReadFile(idFile)
	rc2, err := initIdentities(idFile)
	after, _ := os.ReadFile(idFile)
	if err != nil || strings.Join(rc, ",") != strings.Join(rc2, ",") || string(before) != string(after) {
		t.Errorf("second init changed things: %v", err)
	}
	if err := os.WriteFile(recFile, []byte("# public\n"+strings.Join(rc, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	secrets := strings.Fields(strings.NewReplacer("# ", "").Replace(string(after)))
	var ids []string
	for _, f := range secrets {
		if strings.HasPrefix(f, "AGE-SECRET-KEY-") {
			ids = append(ids, f)
		}
	}
	linkkey.SetForTest(t, strings.Join(ids, ","))

	for _, pq := range []bool{false, true} {
		args := []string{"-url", "https://panel.example/sub/TOKEN", "-recipients", recFile}
		if pq {
			args = append(args, "-pq")
		}
		out := captureStdout(t, func() {
			if err := cryptLink(args); err != nil {
				t.Fatal(err)
			}
		})
		got, err := linkkey.DecryptLink(strings.TrimSpace(out))
		if err != nil || got != "https://panel.example/sub/TOKEN" {
			t.Errorf("pq=%v: %q, %v", pq, got, err)
		}
	}
	// No recipient for it: a plain message.
	os.WriteFile(recFile, []byte("# none yet\n"), 0o644)
	if err := cryptLink([]string{"-url", "https://panel.example/sub/TOKEN", "-recipients", recFile}); err == nil || !strings.Contains(err.Error(), "no recipient") {
		t.Errorf("empty recipients: %v", err)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	f()
	w.Close()
	os.Stdout = old
	b := make([]byte, 1<<16)
	n, _ := r.Read(b)
	return string(b[:n])
}
