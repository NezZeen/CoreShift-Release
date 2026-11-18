package supervisor

import (
	"context"
	"os"
	"sync"
	"time"

	"coreshift/engine/internal/core"
)

// coreVersions remembers what each core binary said its version is, until
// the file changes: a core update replaces it.
type coreVersions struct {
	mu sync.Mutex
	m  map[string]coreVersion
}

type coreVersion struct {
	size    int64
	mod     time.Time
	version string
	at      time.Time
}

// versionRetry is how long a core that did not say its version is left
// before it is asked again: the first run of a binary can take longer than
// the question's timeout (an antivirus scans it on Windows), and the answer
// kept for good would leave the old form of the config in place until the
// core is updated.
const versionRetry = time.Minute

// versionNow is the clock of the version cache; tests move it.
var versionNow = time.Now

// coreVersion is the version of core k, for the config to take the form
// it knows (core.Options.Version); empty when the core does not say. Only
// a config with fragmenting asks: the rest is written the same for every
// version.
func (s *Supervisor) coreVersion(ctx context.Context, cfg Config, k core.Kind) string {
	if !cfg.Fragment || k != core.Xray {
		return ""
	}
	bin := cfg.Binaries[k]
	st, err := os.Stat(bin)
	if err != nil {
		return ""
	}
	v := &s.versions
	v.mu.Lock()
	defer v.mu.Unlock()
	if c, ok := v.m[bin]; ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) && (c.version != "" || versionNow().Sub(c.at) < versionRetry) {
		return c.version
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ver, _ := versionOf(ctx, k, bin)
	if v.m == nil {
		v.m = map[string]coreVersion{}
	}
	v.m[bin] = coreVersion{size: st.Size(), mod: st.ModTime(), version: ver, at: versionNow()}
	return ver
}

// versionOf asks a core its version; tests replace it.
var versionOf = core.Version
