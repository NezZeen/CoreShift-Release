package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"coreshift/engine/internal/apps"
	"coreshift/engine/internal/core"
	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/node"
	"coreshift/engine/internal/store"
)

// Store endpoints:
//
//	GET    /v1/info                            version, installed cores, TUN availability
//	GET    /v1/settings
//	PUT    /v1/settings                        the whole settings object
//	GET    /v1/settings/defaults               the settings of a fresh install, for «Вернуть настройки по умолчанию»
//	GET    /v1/subscriptions
//	POST   /v1/subscriptions                   {"url": …} or {"content": …}, optional "name", "user_agent"
//	GET    /v1/subscriptions/{id}
//	GET    /v1/subscriptions/{id}/url          {"url": …}, the whole link, which the others mask; 403 for a locked subscription (api_locked.go)
//	PATCH  /v1/subscriptions/{id}              {"name"?, "url"?, "user_agent"?, "content"?}; a locked subscription takes only the name
//	DELETE /v1/subscriptions/{id}
//	POST   /v1/subscriptions/{id}/refresh
//	POST   /v1/subscriptions/{id}/move         {"index": n}
//	POST   /v1/subscriptions/{id}/hidden       {"fingerprints": […], "hidden": true|false}: remove servers from the list or bring them back
//	GET    /v1/selection
//	PUT    /v1/selection                       {"subscription": id, "fingerprint": …, "name": …}
//	POST   /v1/latency                         {"subscription": id} or {} for all; results also arrive as events; 409 while a test of latency or of the servers' speed runs
//	DELETE /v1/latency                         stop the running latency test, keeping the results so far
//	POST   /v1/speedtest/nodes                 {"subscription"?, "nodes"?: [fingerprints], "bytes"?}: download speed of the servers, one after another; 202 with {total, bytes, estimate} at once, progress as "nodespeed" events
//	GET    /v1/speedtest/nodes                 how that test stands (NodeSpeedStatus), and whether the device is on mobile data
//	DELETE /v1/speedtest/nodes                 stop it, keeping the results so far
//	GET    /v1/apps                            running programs, for routing apps around the tunnel
//	POST   /v1/cores/return                    move back to the primary core now
//	GET    /v1/cores/updates                   the latest release of each installed core
//	POST   /v1/cores/{kind}/update             install the latest release of a core
//	GET    /v1/app-update                      the state of updates of CoreShift itself
//	POST   /v1/app-update/check                check now; the result arrives as app-update events
//	POST   /v1/app-update/install              install the downloaded update now
func (a *api) routeStore(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/apps", a.runningApps)
	mux.HandleFunc("POST /v1/cores/return", a.returnToPrimary)
	mux.HandleFunc("GET /v1/cores/updates", a.coreUpdates)
	mux.HandleFunc("POST /v1/cores/{kind}/update", a.updateCore)
	mux.HandleFunc("GET /v1/info", a.info)
	mux.HandleFunc("GET /v1/app-update", a.appUpdate)
	mux.HandleFunc("POST /v1/app-update/check", a.checkAppUpdate)
	mux.HandleFunc("POST /v1/app-update/install", a.installAppUpdate)
	mux.HandleFunc("GET /v1/settings", a.withStore(a.getSettings))
	mux.HandleFunc("PUT /v1/settings", a.withStore(a.putSettings))
	mux.HandleFunc("GET /v1/settings/defaults", a.settingsDefaults)
	mux.HandleFunc("GET /v1/subscriptions", a.withStore(a.listSubscriptions))
	mux.HandleFunc("POST /v1/subscriptions", a.withStore(a.addSubscription))
	mux.HandleFunc("GET /v1/subscriptions/{id}", a.withStore(a.getSubscription))
	mux.HandleFunc("GET /v1/subscriptions/{id}/url", a.withStore(a.subscriptionURL))
	mux.HandleFunc("PATCH /v1/subscriptions/{id}", a.withStore(a.editSubscription))
	mux.HandleFunc("DELETE /v1/subscriptions/{id}", a.withStore(a.removeSubscription))
	mux.HandleFunc("POST /v1/subscriptions/{id}/refresh", a.withStore(a.refreshSubscription))
	mux.HandleFunc("POST /v1/subscriptions/{id}/move", a.withStore(a.moveSubscription))
	mux.HandleFunc("POST /v1/subscriptions/{id}/hidden", a.withStore(a.hideNodes))
	a.routeServerConfig(mux)
	mux.HandleFunc("GET /v1/selection", a.withStore(a.getSelection))
	mux.HandleFunc("PUT /v1/selection", a.withStore(a.putSelection))
	mux.HandleFunc("POST /v1/latency", a.withStore(a.testLatency))
	mux.HandleFunc("DELETE /v1/latency", a.stopLatency)
	mux.HandleFunc("POST /v1/speedtest/nodes", a.withStore(a.startNodeSpeed))
	mux.HandleFunc("GET /v1/speedtest/nodes", a.nodeSpeedStatus)
	mux.HandleFunc("DELETE /v1/speedtest/nodes", a.stopNodeSpeed)
}

func (a *api) withStore(h func(http.ResponseWriter, *http.Request, *store.Store)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st := a.svc.Store()
		if st == nil {
			writeError(w, http.StatusServiceUnavailable, errors.New("the daemon runs without a store"))
			return
		}
		h(w, r, st)
	}
}

type coreInfo struct {
	Kind      core.Kind `json:"kind"`
	Installed bool      `json:"installed"`
	Version   string    `json:"version,omitempty"`
	// Features is what the core supports ("protocol:vless", "transport:ws",
	// "reality"…), for the compatibility table.
	Features []core.Feature `json:"features"`
}

func (a *api) info(w http.ResponseWriter, r *http.Request) {
	var cores []coreInfo
	versions := a.svc.CoreVersions(r.Context())
	for _, ad := range core.Adapters() {
		k := ad.Kind()
		cores = append(cores, coreInfo{Kind: k, Installed: a.svc.cfg.Binaries[k] != "", Version: versions[k], Features: core.Features(k)})
	}
	// A code, not a sentence: the app words it in its language, with the
	// Russian text going along for apps before the codes.
	tunCode := a.svc.cfg.TUNUnavailable
	if tunCode == "" && a.svc.cfg.Binaries[core.SingBox] == "" {
		tunCode = "tun.unavailable.no_singbox"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":              Version,
		"build":                BuildNumber(),
		"commit":               Commit,
		"cores":                cores,
		"tun_available":        tunCode == "",
		"tun_unavailable":      msg.New(tunCode).String(),
		"tun_unavailable_code": tunCode,
		"store":                a.svc.Store() != nil,
		// The port of the proxy without the TUN layer.
		"proxy_port": a.svc.cfg.Listen.Port(),
	})
}

func (a *api) runningApps(w http.ResponseWriter, r *http.Request) {
	list, err := apps.Running()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// The daemon and the cores bypass the tunnel anyway.
	own := map[string]bool{}
	for _, bin := range a.svc.cfg.Binaries {
		own[strings.ToLower(filepath.Base(bin))] = true
	}
	if self, err := os.Executable(); err == nil {
		own[strings.ToLower(filepath.Base(self))] = true
	}
	out := list[:0]
	for _, app := range list {
		if !own[strings.ToLower(app.Name)] {
			out = append(out, app)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) returnToPrimary(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.ReturnToPrimary(r.Context()); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, a.svc.Status())
}

func (a *api) coreUpdates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.svc.CheckCoreUpdates(r.Context()))
}

func (a *api) updateCore(w http.ResponseWriter, r *http.Request) {
	k := core.Kind(r.PathValue("kind"))
	if _, ok := core.ByKind(k); !ok {
		writeError(w, http.StatusNotFound, fmt.Errorf("unknown core %q", k))
		return
	}
	v, err := a.svc.UpdateCore(r.Context(), k)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"kind": string(k), "version": v})
}

func (a *api) appUpdate(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.svc.AppUpdateState())
}

func (a *api) checkAppUpdate(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.CheckAppUpdate(); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, a.svc.AppUpdateState())
}

func (a *api) installAppUpdate(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.InstallAppUpdate(); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusAccepted, a.svc.AppUpdateState())
}

func (a *api) getSettings(w http.ResponseWriter, r *http.Request, st *store.Store) {
	writeJSON(w, http.StatusOK, st.Settings())
}

// settingsDefaults answers the settings of a fresh install. Nothing is
// changed: the app picks the parts it resets and saves them with PUT.
func (a *api) settingsDefaults(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, store.Defaults())
}

func (a *api) putSettings(w http.ResponseWriter, r *http.Request, st *store.Store) {
	// Unknown fields are rejected: a typo would otherwise silently reset
	// a setting to its zero value.
	set := st.Settings()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&set); err != nil {
		writeBodyError(w, "invalid settings", err)
		return
	}
	before := st.Settings().Routing
	saved, err := st.SetSettings(set)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	a.svc.geoSettingsChanged(before, saved.Routing)
	writeJSON(w, http.StatusOK, saved)
}

// subscriptionView is a subscription as the UI shows it: nodes without
// their credentials, with the cores able to run each, and the link without
// its access token (maskURL).
type subscriptionView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	URL         string `json:"url,omitempty"`
	// Insecure: the link is plain http://, and its token crosses the
	// network as it is.
	Insecure  bool       `json:"insecure,omitempty"`
	UserAgent string     `json:"user_agent,omitempty"`
	Info      store.Info `json:"info"`
	Format    string     `json:"format"`
	Nodes     []nodeView `json:"nodes"`
	Skipped   []string   `json:"skipped,omitempty"`
	// Auto is the fingerprints of the servers the panel set up for automatic
	// selection: the connection moves down them when a server stops answering.
	Auto []string `json:"auto,omitempty"`
	// Provider is the routing the panel sent with its servers, when it sent
	// one.
	Provider *providerView `json:"provider,omitempty"`
	// Locked: the provider keeps the settings hidden (api_locked.go); the
	// link and the servers' parameters are not in this view, and the app
	// shows no button for what would give them out.
	Locked     bool      `json:"locked,omitempty"`
	AddedAt    time.Time `json:"added_at"`
	UpdatedAt  time.Time `json:"updated_at,omitzero"`
	CheckedAt  time.Time `json:"checked_at,omitzero"`
	NextUpdate time.Time `json:"next_update,omitzero"`
	LastError  string    `json:"last_error,omitempty"`
	// LostEdits are the servers' own JSON whose server the subscription no
	// longer has; the app offers to delete them.
	LostEdits []lostEdit `json:"lost_edits,omitempty"`
}

type nodeView struct {
	Fingerprint string        `json:"fingerprint"`
	Name        string        `json:"name"`
	Protocol    node.Protocol `json:"protocol"`
	Transport   string        `json:"transport"`
	Security    string        `json:"security"`
	Server      string        `json:"server"`
	Port        uint16        `json:"port"`
	// Cores is the auto-swap chain for this node; empty means no installed
	// core can run it.
	Cores []core.Kind `json:"cores"`
	// The last latency test, if the node was tested since the daemon
	// started.
	LatencyMS     int64  `json:"latency_ms,omitempty"`
	LatencyError  string `json:"latency_error,omitempty"`
	LatencyCore   string `json:"latency_core,omitempty"`
	LatencyMethod string `json:"latency_method,omitempty"`
	// LatencyErrorCode is the kind of failure (NodeLatency.ErrorCode);
	// LatencyAt when the test was.
	LatencyErrorCode string    `json:"latency_error_code,omitempty"`
	LatencyAt        time.Time `json:"latency_at,omitzero"`
	// The last speed test of the server (nodespeed.go): its download speed
	// in Mbit/s, or the error, and when; kept across restarts.
	SpeedMbps   float64 `json:"speed_mbps,omitempty"`
	SpeedBytes  int64   `json:"speed_bytes,omitempty"`
	SpeedSource string  `json:"speed_source,omitempty"`
	// SpeedUpMbps is the upload speed, when the test measured it;
	// SpeedLatencyMS the delay to the speedtest.net server and SpeedServer,
	// SpeedCountry which one it was.
	SpeedUpMbps    float64        `json:"speed_up_mbps,omitempty"`
	SpeedLatencyMS int64          `json:"speed_latency_ms,omitempty"`
	SpeedServer    string         `json:"speed_server,omitempty"`
	SpeedCountry   string         `json:"speed_country,omitempty"`
	SpeedError     string         `json:"speed_error,omitempty"`
	SpeedErrorCode string         `json:"speed_error_code,omitempty"`
	SpeedErrorArgs map[string]any `json:"speed_error_args,omitempty"`
	SpeedAt        time.Time      `json:"speed_at,omitzero"`
	// Hidden: the user removed the server from the list (Subscription.Hidden);
	// it is listed so that it can be brought back.
	Hidden bool `json:"hidden,omitempty"`
	// Edited lists the cores whose JSON for this server the user changed;
	// the server then runs on them alone. Conflict: the subscription changed
	// the server after such an edit (api_servercfg.go).
	Edited   []string `json:"edited,omitempty"`
	Conflict bool     `json:"conflict,omitempty"`
}

// nodeView describes n, whose fingerprint is fp.
//
// locked is a server of a locked subscription: only what the list needs
// goes out, the name, the protocol, the cores, the ping and the speed, and
// no address, port or transport (api_locked.go).
func (a *api) nodeView(subID string, n *node.Node, fp string, locked bool) nodeView {
	cores := a.svc.Compatible(n)
	if cores == nil {
		cores = []core.Kind{}
	}
	v := nodeView{
		Fingerprint: fp, Name: n.Name, Protocol: n.Protocol,
		Transport: n.TransportLabel(), Security: n.SecurityLabel(),
		Server: n.Server, Port: n.Port, Cores: cores,
	}
	if locked {
		v.Transport, v.Security, v.Server, v.Port = "", "", "", 0
	} else {
		v.Edited = editedCores(n)
	}
	if l, ok := a.svc.Latency(subID, v.Fingerprint); ok {
		v.LatencyMS, v.LatencyError, v.LatencyCore, v.LatencyMethod = l.LatencyMS, l.Error, l.Core, l.Method
		v.LatencyErrorCode, v.LatencyAt = l.ErrorCode, l.TestedAt
	}
	if sp, ok := a.svc.NodeSpeed(subID, v.Fingerprint); ok {
		v.SpeedMbps, v.SpeedBytes, v.SpeedSource, v.SpeedAt = sp.Mbps, sp.Bytes, sp.Source, sp.TestedAt
		v.SpeedUpMbps, v.SpeedLatencyMS, v.SpeedServer, v.SpeedCountry = sp.UpMbps, sp.LatencyMS, sp.Server, sp.Country
		v.SpeedError, v.SpeedErrorCode, v.SpeedErrorArgs = sp.Error, sp.ErrorCode, sp.ErrorArgs
	}
	if locked {
		if v.LatencyError != "" {
			v.LatencyError = lockedError
		}
		if v.SpeedError != "" {
			v.SpeedError, v.SpeedErrorArgs = lockedError, nil
		}
	}
	return v
}

func (a *api) subscriptionView(sub *store.Subscription, set store.Settings) subscriptionView {
	v := subscriptionView{
		ID: sub.ID, Name: sub.Name, DisplayName: sub.DisplayName(), URL: maskURL(sub.URL), Insecure: sub.Insecure(), UserAgent: sub.UserAgent,
		Info: sub.Info, Format: sub.Format, Nodes: make([]nodeView, len(sub.Nodes)), Skipped: sub.Skipped, Auto: sub.Auto,
		AddedAt: sub.AddedAt, UpdatedAt: sub.UpdatedAt, CheckedAt: sub.CheckedAt,
		NextUpdate: store.NextRefresh(sub, set), LastError: sub.LastError,
		Provider: providerSummary(sub),
	}
	locked := sub.IsLocked()
	if locked {
		// Neither the link nor what the parser says of the entries it
		// skipped, nor the last error, which a core or the network may
		// word with the address.
		v.URL, v.Insecure, v.Skipped, v.UserAgent = "", false, nil, ""
		v.Locked = true
		if v.Provider != nil {
			// The panel's rules may name the servers' addresses: only the
			// counts are shown.
			v.Provider.Samples, v.Provider.Notes = []providerSample{}, nil
		}
		if v.LastError != "" {
			v.LastError = lockedError
		}
	}
	fps := sub.Fingerprints()
	for i := range sub.Nodes {
		v.Nodes[i] = a.nodeView(sub.ID, &sub.Nodes[i], fps[i], locked)
		v.Nodes[i].Hidden = sub.IsHidden(fps[i])
	}
	if !locked {
		for _, o := range sub.Overrides {
			if o.Gone {
				v.LostEdits = append(v.LostEdits, lostEdit{Name: o.Name, Fingerprint: o.Fingerprint, Core: o.Core})
				continue
			}
			if o.Conflict {
				for i := range sub.Nodes {
					if sub.Nodes[i].Name == o.Name && fps[i] == o.Fingerprint {
						v.Nodes[i].Conflict = true
					}
				}
			}
		}
	}
	return v
}

func (a *api) listSubscriptions(w http.ResponseWriter, r *http.Request, st *store.Store) {
	set := st.Settings()
	subs := st.Subscriptions()
	out := make([]subscriptionView, len(subs))
	for i := range subs {
		out[i] = a.subscriptionView(&subs[i], set)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) getSubscription(w http.ResponseWriter, r *http.Request, st *store.Store) {
	sub, ok := st.Subscription(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, store.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, a.subscriptionView(&sub, st.Settings()))
}

// subscriptionURL answers the whole link, for the one place the UI needs
// it: the QR code that adds the subscription on a phone.
func (a *api) subscriptionURL(w http.ResponseWriter, r *http.Request, st *store.Store) {
	sub, ok := st.Subscription(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, store.ErrNotFound)
		return
	}
	if sub.IsLocked() {
		writeLocked(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": sub.URL})
}

// maskURL is a subscription link fit to show and to tell links apart:
// scheme and host, then "/…" and the last four characters of the rest when
// it is long enough to keep its secret without them. The path and query,
// which carry the access token, and any user name and password are left
// out. The app makes the same of a link to compare (maskedUrl in Dart).
func maskURL(raw string) string {
	if raw == "" {
		return ""
	}
	i := strings.Index(raw, "://")
	if i < 0 {
		return "…"
	}
	authority, rest := raw[i+3:], ""
	if j := strings.IndexAny(authority, "/?#"); j >= 0 {
		authority, rest = authority[:j], authority[j:]
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	head := strings.ToLower(raw[:i]) + "://" + strings.ToLower(authority)
	r := []rune(rest)
	switch {
	case len(r) == 0 || rest == "/":
		return head
	case len(r) < 12:
		return head + "/…"
	}
	return head + "/…" + string(r[len(r)-4:])
}

func (a *api) addSubscription(w http.ResponseWriter, r *http.Request, st *store.Store) {
	var req struct {
		Name      string `json:"name"`
		URL       string `json:"url"`
		Content   string `json:"content"`
		UserAgent string `json:"user_agent"`
	}
	if !decode(w, r, &req) {
		return
	}
	// Not the request context: a UI closing mid-fetch should still get the
	// subscription added.
	ctx, cancel := backgroundCtx(time.Minute)
	defer cancel()
	sub, err := st.Add(ctx, store.AddRequest{Name: req.Name, URL: req.URL, Content: req.Content, UserAgent: req.UserAgent})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.subscriptionView(&sub, st.Settings()))
}

func (a *api) editSubscription(w http.ResponseWriter, r *http.Request, st *store.Store) {
	var e store.Edit
	if !decode(w, r, &e) {
		return
	}
	if (e.URL != nil || e.UserAgent != nil || e.Content != nil) && a.refuseLocked(w, st, r.PathValue("id")) {
		return
	}
	ctx, cancel := backgroundCtx(time.Minute)
	defer cancel()
	sub, err := st.Edit(ctx, r.PathValue("id"), e)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.subscriptionView(&sub, st.Settings()))
}

func (a *api) removeSubscription(w http.ResponseWriter, r *http.Request, st *store.Store) {
	if err := st.Remove(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) refreshSubscription(w http.ResponseWriter, r *http.Request, st *store.Store) {
	ctx, cancel := backgroundCtx(time.Minute)
	defer cancel()
	sub, err := st.Refresh(ctx, r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.subscriptionView(&sub, st.Settings()))
}

func (a *api) moveSubscription(w http.ResponseWriter, r *http.Request, st *store.Store) {
	var req struct {
		Index *int `json:"index"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Index == nil {
		writeError(w, http.StatusBadRequest, errors.New(`need "index"`))
		return
	}
	if err := st.Move(r.PathValue("id"), *req.Index); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) hideNodes(w http.ResponseWriter, r *http.Request, st *store.Store) {
	var req struct {
		Fingerprints []string `json:"fingerprints"`
		Hidden       *bool    `json:"hidden"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Hidden == nil || len(req.Fingerprints) == 0 {
		writeError(w, http.StatusBadRequest, errors.New(`need "fingerprints" and "hidden"`))
		return
	}
	sub, err := st.SetHidden(r.PathValue("id"), req.Fingerprints, *req.Hidden)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.subscriptionView(&sub, st.Settings()))
}

type selectionView struct {
	store.Selection
	// Available is false when the selected node left its subscription.
	Available bool      `json:"available"`
	Node      *nodeView `json:"node,omitempty"`
}

func (a *api) selectionView(st *store.Store) selectionView {
	sel, n, ok := st.Selected()
	v := selectionView{Selection: sel, Available: ok}
	if ok {
		nv := a.nodeView(sel.Subscription, &n, n.Fingerprint(), a.svc.subLocked(sel.Subscription))
		v.Node = &nv
	}
	return v
}

func (a *api) getSelection(w http.ResponseWriter, r *http.Request, st *store.Store) {
	writeJSON(w, http.StatusOK, a.selectionView(st))
}

func (a *api) putSelection(w http.ResponseWriter, r *http.Request, st *store.Store) {
	var req store.Selection
	if !decode(w, r, &req) {
		return
	}
	if _, err := st.Select(req.Subscription, req.Fingerprint, req.Name); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.selectionView(st))
}

func (a *api) testLatency(w http.ResponseWriter, r *http.Request, st *store.Store) {
	var req struct {
		Subscription string `json:"subscription"`
	}
	if !decode(w, r, &req) {
		return
	}
	// No limit of its own: TestLatency has one that grows with the list,
	// and the app can stop it (DELETE).
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, err := a.svc.TestLatency(ctx, req.Subscription)
	switch {
	case errors.Is(err, ErrTestRunning), errors.Is(err, ErrNodeSpeedRunning):
		writeError(w, http.StatusConflict, err)
	case err != nil:
		writeError(w, http.StatusBadRequest, err)
	default:
		writeJSON(w, http.StatusOK, res)
	}
}

func (a *api) stopLatency(w http.ResponseWriter, r *http.Request) {
	a.svc.StopLatencyTest()
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) startNodeSpeed(w http.ResponseWriter, r *http.Request, st *store.Store) {
	var req NodeSpeedRequest
	if !decode(w, r, &req) {
		return
	}
	res, err := a.svc.StartNodeSpeed(req)
	switch {
	case errors.Is(err, ErrNodeSpeedRunning), errors.Is(err, ErrTestRunning):
		writeError(w, http.StatusConflict, err)
	case err != nil:
		writeError(w, http.StatusBadRequest, err)
	default:
		writeJSON(w, http.StatusAccepted, res)
	}
}

func (a *api) nodeSpeedStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.svc.NodeSpeedStatus())
}

func (a *api) stopNodeSpeed(w http.ResponseWriter, r *http.Request) {
	a.svc.StopNodeSpeed()
	writeJSON(w, http.StatusOK, a.svc.NodeSpeedStatus())
}

// decode reads a JSON body; an empty body decodes as {}.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		writeBodyError(w, "invalid request", err)
		return false
	}
	return true
}

func writeStoreError(w http.ResponseWriter, err error) {
	var fe *store.FetchError
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err)
	case errors.Is(err, store.ErrExists), errors.Is(err, store.ErrServersExist):
		writeError(w, http.StatusConflict, err)
	case errors.As(err, &fe):
		writeError(w, http.StatusBadGateway, err)
	default:
		writeError(w, http.StatusBadRequest, err)
	}
}
