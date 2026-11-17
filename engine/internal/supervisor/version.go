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
}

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
	if c, ok := v.m[bin]; ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) {
		return c.version
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ver, _ := core.Version(ctx, k, bin)
	if v.m == nil {
		v.m = map[string]coreVersion{}
	}
	v.m[bin] = coreVersion{size: st.Size(), mod: st.ModTime(), version: ver}
	return ver
}
