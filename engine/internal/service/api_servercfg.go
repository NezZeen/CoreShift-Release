package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/node"
	"coreshift/engine/internal/store"
)

// The JSON of a server (part B of the plan). A server is addressed by its
// subscription and fingerprint, with "name" for servers that share one:
//
//	GET    /v1/servers/{sub}/{fp}/config?core=xray|sing-box&name=   {outbound, subscription_outbound, full, edited, conflict, …}
//	PUT    /v1/servers/{sub}/{fp}/config                            {core, name?, outbound}: checks, then saves
//	DELETE /v1/servers/{sub}/{fp}/config?core=&name=                back to the subscription's version
//	POST   /v1/servers/{sub}/{fp}/config/check                      {core, name?, outbound}: the same checks, nothing saved
//	POST   /v1/servers/{sub}/{fp}/config/resolve                    {core, name?, action: "keep"|"subscription"} for a conflict
//	DELETE /v1/subscriptions/{sub}/overrides?name=&core=            drop the edit of a server the subscription lost
//
// A locked subscription's servers answer 403 to all of it (refuseLocked).

// maxOutboundBody bounds the body of a PUT: one outbound.
const maxOutboundBody = 512 << 10

// serverConfigTimeout bounds a check by the core.
const serverConfigTimeout = 45 * time.Second

type serverConfigView struct {
	Core string `json:"core"`
	// Outbound is what the editor shows: the user's own, else the
	// subscription's. Subscription is the subscription's, always.
	Outbound     string `json:"outbound"`
	Subscription string `json:"subscription_outbound"`
	// Full is the whole config the core is run with, read only: the secrets
	// of the engine's own inbound are hidden.
	Full      string `json:"full"`
	FullError string `json:"full_error,omitempty"`
	Edited    bool   `json:"edited"`
	Conflict  bool   `json:"conflict"`
	// Unsupported says why the core cannot run this server (no outbound).
	Unsupported string `json:"unsupported,omitempty"`
	Installed   bool   `json:"installed"`
	// Pinned: the server runs on this core only, because of its edit.
	Pinned bool `json:"pinned"`
}

type serverConfigRequest struct {
	Core     string          `json:"core"`
	Name     string          `json:"name"`
	Outbound json.RawMessage `json:"outbound"`
	Action   string          `json:"action"`
}

func (a *api) routeServerConfig(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/servers/{sub}/{fp}/config", a.withStore(a.getServerConfig))
	mux.HandleFunc("PUT /v1/servers/{sub}/{fp}/config", a.withStore(a.putServerConfig))
	mux.HandleFunc("DELETE /v1/servers/{sub}/{fp}/config", a.withStore(a.deleteServerConfig))
	mux.HandleFunc("POST /v1/servers/{sub}/{fp}/config/check", a.withStore(a.checkServerConfig))
	mux.HandleFunc("POST /v1/servers/{sub}/{fp}/config/resolve", a.withStore(a.resolveServerConfig))
	mux.HandleFunc("DELETE /v1/subscriptions/{sub}/overrides", a.withStore(a.dropOverride))
}

// serverTarget finds the server and the core the request is about, or
// answers; locked subscriptions are refused first.
func (a *api) serverTarget(w http.ResponseWriter, st *store.Store, subID, fp, name, kind string) (node.Node, core.Kind, bool) {
	if a.refuseLocked(w, st, subID) {
		return node.Node{}, "", false
	}
	k := core.Kind(kind)
	if !core.Editable(k) {
		writeError(w, http.StatusBadRequest, core.ErrNotEditable)
		return node.Node{}, "", false
	}
	n, ok := st.Node(subID, fp, name)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such server in this subscription"))
		return node.Node{}, "", false
	}
	return n, k, true
}

// outboundText is the outbound of a request: a JSON string holding the
// text of the editor, or the object itself.
func outboundText(raw json.RawMessage) []byte {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return []byte(s)
		}
	}
	return raw
}

func (a *api) getServerConfig(w http.ResponseWriter, r *http.Request, st *store.Store) {
	q := r.URL.Query()
	n, k, ok := a.serverTarget(w, st, r.PathValue("sub"), r.PathValue("fp"), q.Get("name"), q.Get("core"))
	if !ok {
		return
	}
	v := serverConfigView{Core: string(k), Installed: a.svc.cfg.Binaries[k] != ""}
	base, err := core.Outbound(k, &n)
	if err != nil {
		v.Unsupported = err.Error()
		writeJSON(w, http.StatusOK, v)
		return
	}
	v.Subscription, v.Outbound = string(base), string(base)
	if o, has := st.OverrideOf(r.PathValue("sub"), n.Name, n.Fingerprint(), string(k)); has {
		// The file keeps it compact.
		var pretty bytes.Buffer
		if json.Indent(&pretty, o.Outbound, "", "  ") != nil {
			pretty.Write(o.Outbound)
		}
		v.Outbound, v.Edited, v.Conflict, v.Pinned = pretty.String(), true, o.Conflict, true
	}
	ad, _ := core.ByKind(k)
	cfg, err := ad.Render(&n, a.svc.serverConfigOptions(r.Context(), k))
	if err == nil {
		cfg, err = core.MaskInbounds(cfg)
	}
	if err != nil {
		v.FullError = err.Error()
	} else {
		v.Full = string(cfg)
	}
	writeJSON(w, http.StatusOK, v)
}

// writeOutboundError answers a refused outbound: 400 with the text and, for
// a syntax error, its line.
func writeOutboundError(w http.ResponseWriter, err error) {
	body := map[string]any{"error": strings.TrimSpace(err.Error())}
	var oe *core.OutboundError
	switch {
	case errors.As(err, &oe):
		body["line"] = oe.Line
		body["error"] = oe.Error()
		body["kind"] = "syntax"
	case errors.Is(err, ErrCoreMissing):
		body["kind"] = "core-missing"
	default:
		body["kind"] = "core"
	}
	writeJSON(w, http.StatusBadRequest, body)
}

func (a *api) readOutbound(w http.ResponseWriter, r *http.Request) (serverConfigRequest, bool) {
	var req serverConfigRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxOutboundBody)
	return req, decode(w, r, &req)
}

func (a *api) checkServerConfig(w http.ResponseWriter, r *http.Request, st *store.Store) {
	req, ok := a.readOutbound(w, r)
	if !ok {
		return
	}
	n, k, ok := a.serverTarget(w, st, r.PathValue("sub"), r.PathValue("fp"), req.Name, req.Core)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), serverConfigTimeout)
	defer cancel()
	if err := a.svc.CheckServerOutbound(ctx, k, n, outboundText(req.Outbound)); err != nil {
		writeOutboundError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *api) putServerConfig(w http.ResponseWriter, r *http.Request, st *store.Store) {
	req, ok := a.readOutbound(w, r)
	if !ok {
		return
	}
	subID := r.PathValue("sub")
	n, k, ok := a.serverTarget(w, st, subID, r.PathValue("fp"), req.Name, req.Core)
	if !ok {
		return
	}
	text := outboundText(req.Outbound)
	ctx, cancel := context.WithTimeout(r.Context(), serverConfigTimeout)
	defer cancel()
	if err := a.svc.CheckServerOutbound(ctx, k, n, text); err != nil {
		writeOutboundError(w, err)
		return
	}
	// The user's own text, in their order of keys.
	if _, err := st.SetOverride(subID, n.Fingerprint(), n.Name, string(k), bytes.TrimSpace(text)); err != nil {
		writeStoreError(w, err)
		return
	}
	a.getServerConfig(w, serverGet(r, n, k), st)
}

// serverGet is r made into the GET of the same server and core.
func serverGet(r *http.Request, n node.Node, k core.Kind) *http.Request {
	r2 := r.Clone(r.Context())
	r2.URL.RawQuery = "core=" + string(k) + "&name=" + url.QueryEscape(n.Name)
	return r2
}

func (a *api) deleteServerConfig(w http.ResponseWriter, r *http.Request, st *store.Store) {
	q := r.URL.Query()
	subID := r.PathValue("sub")
	n, k, ok := a.serverTarget(w, st, subID, r.PathValue("fp"), q.Get("name"), q.Get("core"))
	if !ok {
		return
	}
	if err := st.ClearOverride(subID, n.Name, n.Fingerprint(), string(k)); err != nil {
		a.overrideError(w, err)
		return
	}
	a.getServerConfig(w, serverGet(r, n, k), st)
}

func (a *api) resolveServerConfig(w http.ResponseWriter, r *http.Request, st *store.Store) {
	req, ok := a.readOutbound(w, r)
	if !ok {
		return
	}
	subID := r.PathValue("sub")
	n, k, ok := a.serverTarget(w, st, subID, r.PathValue("fp"), req.Name, req.Core)
	if !ok {
		return
	}
	var err error
	switch req.Action {
	case "keep":
		err = st.KeepOverride(subID, n.Name, n.Fingerprint(), string(k))
	case "subscription":
		err = st.ClearOverride(subID, n.Name, n.Fingerprint(), string(k))
	default:
		writeError(w, http.StatusBadRequest, errors.New(`"action" is "keep" or "subscription"`))
		return
	}
	if err != nil {
		a.overrideError(w, err)
		return
	}
	a.getServerConfig(w, serverGet(r, n, k), st)
}

func (a *api) dropOverride(w http.ResponseWriter, r *http.Request, st *store.Store) {
	subID := r.PathValue("sub")
	if a.refuseLocked(w, st, subID) {
		return
	}
	q := r.URL.Query()
	if err := st.ClearOverride(subID, q.Get("name"), q.Get("fingerprint"), q.Get("core")); err != nil {
		a.overrideError(w, err)
		return
	}
	sub, _ := st.Subscription(subID)
	writeJSON(w, http.StatusOK, a.subscriptionView(&sub, st.Settings()))
}

func (a *api) overrideError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNoOverride) {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeStoreError(w, err)
}

// editedCores lists the cores n has its own outbound for, in a fixed order.
func editedCores(n *node.Node) []string {
	var out []string
	for k := range n.Override {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// lostEdit is an edit whose server the subscription no longer has.
type lostEdit struct {
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Core        string `json:"core"`
}
