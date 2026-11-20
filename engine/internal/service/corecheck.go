package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/node"
)

// maxCoreSamples bounds the configs a core update is checked with: one per
// kind of server the user has (coreSampleKey), so a few seconds at most.
const maxCoreSamples = 16

// coreSampleKey is what tells two servers apart for a core's config: the
// protocol and what wraps it. Two servers alike in it write configs alike
// but for addresses and keys.
func coreSampleKey(n *node.Node) string {
	sec := "none"
	if n.TLS != nil {
		sec = "tls"
		if n.TLS.Reality != nil {
			sec = "reality"
		}
	}
	return strings.Join([]string{string(n.Protocol), string(n.Transport.Network), sec, n.Flow, n.Cipher, n.Transport.Mode}, "|")
}

// coreSamples returns a server of each kind in the user's subscriptions
// that core k runs, as the configs it writes for them are what a new
// version of k must still take (checkCoreUpdate).
func (s *Service) coreSamples(k core.Kind) []node.Node {
	a, ok := core.ByKind(k)
	st := s.cfg.Store
	if !ok || st == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []node.Node
	for _, sub := range st.Subscriptions() {
		for _, n := range sub.Nodes {
			if a.Supports(&n) != nil {
				continue
			}
			key := coreSampleKey(&n)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, n)
			if len(out) == maxCoreSamples {
				return out
			}
		}
	}
	return out
}

// checkCoreConfigs has the core at bin validate the config it would be
// given for each of nodes, with the options of a connection (fragment as
// set). It returns the nodes it took, and the first refusal.
func (s *Service) checkCoreConfigs(ctx context.Context, k core.Kind, bin string, nodes []node.Node) ([]node.Node, error) {
	a, ok := core.ByKind(k)
	if !ok {
		return nil, fmt.Errorf("unknown core %q", k)
	}
	version, _ := core.Version(ctx, k, bin)
	o := core.Options{Auth: core.NewSOCKSAuth(), Version: version}
	if st := s.cfg.Store; st != nil {
		o.Fragment = st.Settings().Cores.Fragment
	}
	dir, err := os.MkdirTemp(s.coreCheckDir(), "core-check-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var took []node.Node
	var refused error
	for i := range nodes {
		n := nodes[i]
		cfg, err := a.Render(&n, o)
		if err != nil {
			continue // CoreShift cannot write it at all: no test of the core
		}
		path := filepath.Join(dir, a.ConfigName())
		if err := os.WriteFile(path, cfg, 0o600); err != nil {
			return took, err
		}
		if err := core.Check(ctx, k, bin, path, dir); err != nil {
			if refused == nil {
				refused = fmt.Errorf("%s: %w", coreSampleKey(&n), err)
			}
			continue
		}
		took = append(took, n)
	}
	return took, refused
}

// coreCheckDir is where the configs of a check are written: the data
// directory's work folder, which only the service may write.
func (s *Service) coreCheckDir() string {
	if s.cfg.DataDir == "" {
		return os.TempDir()
	}
	dir := filepath.Join(s.cfg.DataDir, "work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return os.TempDir()
	}
	return dir
}

// coreUpdateCheck returns what verifies a new version of k in place of the
// one at bin: the configs of the user's servers that the installed version
// takes must be taken by the new one too. Nil when there is nothing to
// check with: no servers k runs, or none the installed version takes.
func (s *Service) coreUpdateCheck(ctx context.Context, k core.Kind, bin string) func() error {
	samples := s.coreSamples(k)
	if len(samples) == 0 {
		return nil
	}
	took, _ := s.checkCoreConfigs(ctx, k, bin, samples)
	if len(took) == 0 {
		return nil
	}
	return func() error {
		_, err := s.checkCoreConfigs(ctx, k, bin, took)
		return err
	}
}
