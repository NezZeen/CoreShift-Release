package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"coreshift/engine/internal/node"
)

// A server's outbound is what the user may see and change: the one object
// of a core's config that the node turns into. The rest of the config (the
// inbound with its key, the TUN and DNS layers around it, the routing) is
// the engine's and stays out of reach: editing it by hand would open the
// local ports the key closes.

// OutboundTag is the tag the outbound keeps, whatever else is changed: the
// config's routing leads to it.
const OutboundTag = "proxy"

// ErrNotEditable is the answer for a core whose config is not JSON.
var ErrNotEditable = errors.New("only the servers of Xray and sing-box can be edited as JSON")

// Editable reports whether a server's outbound can be edited for core k.
func Editable(k Kind) bool { return k == Xray || k == SingBox }

// OutboundError is a refusal of the user's text, with the line it is at.
type OutboundError struct {
	Line int // 1-based; 0 when the error is not at a place
	Msg  string
}

func (e *OutboundError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
	}
	return e.Msg
}

// baseObj is the outbound k makes of n for a plain run: no resolved
// address, no fragment, no version.
func baseObj(k Kind, n *node.Node) (obj, error) {
	if !Editable(k) {
		return nil, ErrNotEditable
	}
	a, _ := ByKind(k)
	if err := a.Supports(n); err != nil {
		return nil, err
	}
	o := Options{}.withDefaults()
	if k == Xray {
		if native, ok := nativeOf(n, Xray); ok {
			return native, nil
		}
		return xrayOutbound(n, o)
	}
	if n.Protocol == node.WireGuard {
		return singBoxWireGuard(n, o) // an endpoint, in sing-box's config
	}
	return singBoxOutbound(n, o)
}

func mustBase(k Kind, n *node.Node) obj {
	out, _ := baseObj(k, n)
	return out
}

// Outbound returns the outbound k makes of n, as indented JSON, without
// the user's changes (Node.Override): the version the subscription gives.
func Outbound(k Kind, n *node.Node) ([]byte, error) {
	out, err := baseObj(k, n)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(out, "", "  ")
}

// ParseOutbound checks the user's text: JSON, one object, tag "proxy". The
// error is an *OutboundError.
func ParseOutbound(text []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		var se *json.SyntaxError
		switch {
		case errors.Is(err, io.EOF) && len(bytes.TrimSpace(text)) == 0:
			return nil, &OutboundError{Line: 1, Msg: "the outbound is empty"}
		case errors.As(err, &se):
			return nil, &OutboundError{Line: lineAt(text, int(se.Offset)), Msg: se.Error()}
		case errors.Is(err, io.ErrUnexpectedEOF):
			return nil, &OutboundError{Line: lineAt(text, len(text)), Msg: "the JSON ends too early: a bracket or a quote is not closed"}
		}
		return nil, &OutboundError{Line: 1, Msg: err.Error()}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, &OutboundError{Line: 1, Msg: "the outbound must be one JSON object in braces"}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, &OutboundError{Line: lineAt(text, int(dec.InputOffset())), Msg: "unexpected text after the object"}
	}
	if tag, _ := m["tag"].(string); tag != OutboundTag {
		return nil, &OutboundError{Line: tagLine(text), Msg: fmt.Sprintf(`"tag" must stay %q: the config's routing leads to it`, OutboundTag)}
	}
	return m, nil
}

// lineAt is the 1-based line of byte offset off in text.
func lineAt(text []byte, off int) int {
	off = max(0, min(off, len(text)))
	return 1 + bytes.Count(text[:off], []byte("\n"))
}

// tagLine is the line of the first "tag" key, or 1.
func tagLine(text []byte) int {
	if i := bytes.Index(text, []byte(`"tag"`)); i >= 0 {
		return lineAt(text, i)
	}
	return 1
}

// nativeOf returns the outbound the panel wrote for k (node.Node.Native),
// when it has one that reads as an outbound.
func nativeOf(n *node.Node, k Kind) (obj, bool) {
	raw, ok := n.Native[string(k)]
	if !ok || len(raw) == 0 {
		return nil, false
	}
	m, err := ParseOutbound(raw)
	if err != nil {
		return nil, false
	}
	return m, true
}

// overrideOf returns n's own outbound for k, if it has one.
func overrideOf(n *node.Node, k Kind) (obj, bool, error) {
	raw, ok := n.Override[string(k)]
	if !ok || len(raw) == 0 {
		return nil, false, nil
	}
	m, err := ParseOutbound(raw)
	if err != nil {
		return nil, false, fmt.Errorf("%s: the saved outbound of this server: %w", k, err)
	}
	return m, true, nil
}

// withOverride returns the user's outbound ready for a run. base is what
// the node makes without the options of a connection, run what it makes
// with them (the resolved address, the fragment, what the core's version
// takes): whatever the options changed and the user left as it was is
// changed in the user's outbound too, so that the core never has to look
// the server up by name, and the fragment works.
func withOverride(user, base, run obj) obj {
	b, r := normalize(base), normalize(run)
	if reflect.DeepEqual(b, r) {
		return user
	}
	return patch(user, b, r).(obj)
}

// normalize makes v comparable with what the user's text decodes to.
func normalize(v any) any {
	b, _ := json.Marshal(v)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	_ = dec.Decode(&out)
	return out
}

func patch(u, g0, g1 any) any {
	um, uok := u.(obj)
	m0, ok0 := g0.(obj)
	m1, ok1 := g1.(obj)
	if uok && ok0 && ok1 {
		keys := map[string]bool{}
		for k := range m0 {
			keys[k] = true
		}
		for k := range m1 {
			keys[k] = true
		}
		for k := range keys {
			v0, has0 := m0[k]
			v1, has1 := m1[k]
			if has0 == has1 && reflect.DeepEqual(v0, v1) {
				continue
			}
			uv, hasU := um[k]
			switch {
			case has0 && has1 && hasU:
				um[k] = patch(uv, v0, v1)
			case has0 && hasU && reflect.DeepEqual(uv, v0):
				if has1 {
					um[k] = v1
				} else {
					delete(um, k)
				}
			case !has0 && has1 && !hasU:
				um[k] = v1
			}
		}
		return um
	}
	ua, uok := u.([]any)
	a0, ok0 := g0.([]any)
	a1, ok1 := g1.([]any)
	if uok && ok0 && ok1 && len(ua) == len(a0) && len(a0) == len(a1) {
		for i := range ua {
			ua[i] = patch(ua[i], a0[i], a1[i])
		}
		return ua
	}
	if reflect.DeepEqual(u, g0) {
		return g1
	}
	return u
}

// SameOutbound reports whether two outbound texts are the same JSON.
func SameOutbound(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// secretKeys are the keys of an inbound whose values stay out of sight.
var secretKeys = map[string]bool{"password": true, "key": true, "psk": true, "secret": true, "uuid": true, "private_key": true, "privatekey": true}

// MaskInbounds returns the config cfg with the secrets of its inbounds
// (the key the gate and the engine's own checks use) hidden, to show to the
// user: the server's own outbound is the user's, the inbound is the engine's.
func MaskInbounds(cfg []byte) ([]byte, error) {
	var top map[string]any
	if err := json.Unmarshal(cfg, &top); err != nil {
		return nil, err
	}
	if in, ok := top["inbounds"]; ok {
		top["inbounds"] = maskSecrets(in)
	}
	return json.MarshalIndent(top, "", "  ")
}

func maskSecrets(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if _, isStr := e.(string); isStr && secretKeys[strings.ToLower(k)] {
				x[k] = "********"
			} else {
				x[k] = maskSecrets(e)
			}
		}
	case []any:
		for i := range x {
			x[i] = maskSecrets(x[i])
		}
	}
	return v
}
