package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestStoreOfEarlierVersionsIsKept opens the store an earlier CoreShift
// wrote, as users upgrading have it: testdata/upgrade/<version>/store.json
// was written by that version's own service, with its subscription renamed,
// a server selected and sixteen settings changed through its API;
// expect.json is what that service said they were. Everything it said must
// still be so, but what an upgrade changes on purpose (upgraded below).
func TestStoreOfEarlierVersionsIsKept(t *testing.T) {
	// Settings an upgrade sets anew on purpose, once: the latency test
	// moved from ping to the proxy (CoreSettings.upgradeLatency).
	upgraded := map[string]bool{"cores.latency_test": true}
	dirs, err := filepath.Glob(filepath.Join("testdata", "upgrade", "v*"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no stores of earlier versions: %v", err)
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, "store.json"))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "store.json")
			if err := os.WriteFile(path, b, 0o600); err != nil {
				t.Fatal(err)
			}
			var want struct {
				Settings  map[string]any `json:"settings"`
				Selection Selection      `json:"selection"`
				URL       struct {
					URL string `json:"url"`
				} `json:"url"`
			}
			e, err := os.ReadFile(filepath.Join(dir, "expect.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(e, &want); err != nil {
				t.Fatal(err)
			}

			st, err := Open(path, Options{})
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(st.Settings())
			var got map[string]any
			_ = json.Unmarshal(raw, &got)
			var walk func(prefix string, w, g map[string]any)
			walk = func(prefix string, w, g map[string]any) {
				for k, wv := range w {
					key := strings.TrimPrefix(prefix+"."+k, ".")
					gv, ok := g[k]
					if !ok {
						t.Errorf("setting %s is gone", key)
						continue
					}
					if wm, ok := wv.(map[string]any); ok {
						gm, _ := gv.(map[string]any)
						walk(key, wm, gm)
						continue
					}
					if !upgraded[key] && !reflect.DeepEqual(wv, gv) {
						t.Errorf("setting %s: %v, was %v", key, gv, wv)
					}
				}
			}
			walk("", want.Settings, got)

			subs := st.Subscriptions()
			if len(subs) != 1 {
				t.Fatalf("%d subscriptions", len(subs))
			}
			sub := subs[0]
			if sub.Name != "Моя подписка" || sub.URL != want.URL.URL || len(sub.Nodes) != 40 {
				t.Errorf("subscription %q, %q, %d servers", sub.Name, sub.URL, len(sub.Nodes))
			}
			sel, n, ok := st.Selected()
			if !ok || sel.Subscription != want.Selection.Subscription || sel.Fingerprint != want.Selection.Fingerprint || n.Name != want.Selection.Name {
				t.Errorf("selection %+v (%q), was %+v", sel, n.Name, want.Selection)
			}
		})
	}
}
