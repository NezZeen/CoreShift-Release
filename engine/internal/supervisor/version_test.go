package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"coreshift/engine/internal/core"
)

// A core that did not say its version in time is asked again a minute
// later; one that did is not asked again until its file changes.
func TestCoreVersionRetriesAFailure(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "xray")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	answers := []string{"", "26.11.9"}
	asked := 0
	oldNow, oldOf := versionNow, versionOf
	t.Cleanup(func() { versionNow, versionOf = oldNow, oldOf })
	versionNow = func() time.Time { return now }
	versionOf = func(context.Context, core.Kind, string) (string, error) {
		a := answers[min(asked, len(answers)-1)]
		asked++
		return a, nil
	}
	s := &Supervisor{}
	cfg := Config{Fragment: true, Binaries: map[core.Kind]string{core.Xray: bin}}
	ask := func() string { return s.coreVersion(context.Background(), cfg, core.Xray) }

	if v := ask(); v != "" || asked != 1 {
		t.Fatalf("first: %q, asked %d", v, asked)
	}
	now = now.Add(30 * time.Second)
	if v := ask(); v != "" || asked != 1 {
		t.Fatalf("within the minute: %q, asked %d", v, asked)
	}
	now = now.Add(time.Minute)
	if v := ask(); v != "26.11.9" || asked != 2 {
		t.Fatalf("after the minute: %q, asked %d", v, asked)
	}
	now = now.Add(time.Hour)
	if v := ask(); v != "26.11.9" || asked != 2 {
		t.Fatalf("an answer is kept: %q, asked %d", v, asked)
	}
	if v := s.coreVersion(context.Background(), Config{Binaries: cfg.Binaries}, core.Xray); v != "" || asked != 2 {
		t.Fatalf("without fragmenting nothing is asked: %q, asked %d", v, asked)
	}
}
