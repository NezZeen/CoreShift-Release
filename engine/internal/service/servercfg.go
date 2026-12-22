package service

import (
	"encoding/json"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/node"
)

// The JSON of a server (part B): the outbound a core is given for it, which
// the user may read and change for Xray and sing-box. The store keeps the
// changes (store.Override), the cores write them (core.Render); here they
// are checked: syntax, then the whole config the core would run, then the
// core itself.

// ErrCoreMissing means the core that would check the outbound is not
// installed.
var ErrCoreMissing = errors.New("this core is not installed, so it cannot check the outbound")

// serverConfigOptions are the options a config for a check or a view has:
// as for a connection, but the key is a throwaway one.
func (s *Service) serverConfigOptions(ctx context.Context, k core.Kind) core.Options {
	o := core.Options{Key: core.NewKey()}
	if bin := s.cfg.Binaries[k]; bin != "" {
		o.Version, _ = core.Version(ctx, k, bin)
	}
	if st := s.cfg.Store; st != nil {
		o.Fragment = st.Settings().Cores.Fragment
	}
	return o
}

// withOutbound returns a copy of n whose outbound for k is text.
func withOutbound(n node.Node, k core.Kind, text []byte) node.Node {
	own := maps.Clone(n.Override)
	if own == nil {
		own = map[string]json.RawMessage{}
	}
	own[string(k)] = text
	n.Override = own
	return n
}

// CheckServerOutbound checks text as the outbound of n for core k, without
// saving anything: JSON, an object with the tag, the config that comes of
// it, and the core's own check of that config. The error of the first step
// that fails is returned; a syntax error is an *core.OutboundError.
func (s *Service) CheckServerOutbound(ctx context.Context, k core.Kind, n node.Node, text []byte) error {
	a, ok := core.ByKind(k)
	if !ok || !core.Editable(k) {
		return core.ErrNotEditable
	}
	if _, err := core.ParseOutbound(text); err != nil {
		return err
	}
	cfg, err := a.Render(ptr(withOutbound(n, k, text)), s.serverConfigOptions(ctx, k))
	if err != nil {
		return err
	}
	bin := s.cfg.Binaries[k]
	if bin == "" {
		return fmt.Errorf("%w: %s", ErrCoreMissing, k)
	}
	dir, err := os.MkdirTemp(s.coreCheckDir(), "outbound-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, a.ConfigName())
	if err := os.WriteFile(path, cfg, 0o600); err != nil {
		return err
	}
	return core.Check(ctx, k, bin, path, dir)
}

func ptr[T any](v T) *T { return &v }
