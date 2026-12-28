package service

import (
	"errors"
	"sync"
	"time"

	"coreshift/engine/internal/msg"
	"coreshift/engine/internal/redact"
	"coreshift/engine/internal/supervisor"
)

// Event is what the UI receives, as JSON over the API or directly on Android.
type Event struct {
	Time time.Time `json:"time"`
	// Kind is one of: state (a failed connection carries its Error),
	// core-state, swap, core-failed, health, log, tun, dns; "network" when
	// the device lost its network or got it back (Reason "lost", "waiting",
	// "back" or "reconnect", see netwatch.go; Line says it in words);
	// "latency" for node latency tests (Reason "started" and
	// "finished" around one result per node); "store" when settings,
	// subscriptions or the selection
	// changed (Reason says which, see store.Change); "options" when the
	// options for the next connection changed; "ping" for the connected
	// server's latency (LatencyMS and Method, or Error), every few seconds;
	// "traffic" every second while connected (Up, Down and rates); "cores"
	// when a core was updated (Core, Line is the new version; Reason
	// "updated", or "applied" when the running connection moved to it
	// without disconnecting; "tun" with Reason "updated" when the desktop's
	// TUN layer moved to an updated sing-box, coreapply.go); "speedtest"
	// while a speed test runs (see Service.SpeedTest); "rules" for the rule
	// sets of the Russian preset (Reason is the set; Line "builtin",
	// "downloaded" or "updated", or an Error: Line "kept" when the previous
	// copy stays in use, "damaged" when the one on disk was thrown away);
	// "direct" (Reason "blocked") when direct connections do not get
	// through the network while the tunnel works, once a connection: Line
	// says so and what to change, empty when the journal said it lately
	// (direct.go, Status.DirectBlocked); "action" for why a connection is
	// about to change, when not by the app's own buttons (Service.
	// LogAction): Line says it, Source is the journal's source for it,
	// empty for the user's action; "checkup" while Service.Checkup runs
	// (Reason "started", Line the steps' ids; "step" for each step as it
	// finishes, with Step, Status, Line its detail and LatencyMS; "done",
	// Status and Line the verdict's); "nodespeed" while the servers' speed
	// is tested one after another.
	Kind      string `json:"kind"`
	State     State  `json:"state,omitempty"`
	Core      string `json:"core,omitempty"`
	From      string `json:"from,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Error     string `json:"error,omitempty"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	// Line is a line of output; Source says whose (a core, or "tun").
	Line   string `json:"line,omitempty"`
	Source string `json:"source,omitempty"`
	Probe  bool   `json:"probe,omitempty"`
	// Subscription is the ID a store or latency event is about.
	Subscription string `json:"subscription,omitempty"`
	// Fingerprint identifies the node of a latency event.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Method is how a latency or ping result was measured: "icmp", "tcp"
	// or "proxy" (through Core).
	Method string `json:"method,omitempty"`
	// Traffic events, every second while connected: bytes sent and
	// received through the node during this connection, and per second.
	Up       int64 `json:"up,omitempty"`
	Down     int64 `json:"down,omitempty"`
	UpRate   int64 `json:"up_rate,omitempty"`
	DownRate int64 `json:"down_rate,omitempty"`
	// "nodespeed" events, the speed test of the servers in the list (see
	// Service.StartNodeSpeed): Total servers and Bytes, the cap of each, on
	// "started"; for each server, Reason "node" with Mbps, the bytes it
	// downloaded (Bytes), the file's name (Source) and the core, or Error;
	// Reason "done" or "stopped" last, with Bytes all that was downloaded;
	// Reason "testing" says which server (Subscription, Fingerprint) is
	// being measured now, and Reason "rate" its running speed (DownRate or
	// UpRate, bytes per second). A "node" event of a full test adds UpMbps,
	// LatencyMS and the speedtest.net server (TestServer, TestCountry).
	Mbps        float64 `json:"mbps,omitempty"`
	UpMbps      float64 `json:"up_mbps,omitempty"`
	TestServer  string  `json:"test_server,omitempty"`
	TestCountry string  `json:"test_country,omitempty"`
	Bytes       int64   `json:"bytes,omitempty"`
	Total       int     `json:"total,omitempty"`
	// Step and Status of a "checkup" event: which step finished and how
	// (CheckOK, CheckWarn, CheckFail, CheckSkipped).
	Step   string `json:"step,omitempty"`
	Status string `json:"status,omitempty"`
	// Code and Args say in the app's language what Error says, when the
	// event carries an error, else what Line says, when it is a sentence
	// of CoreShift's own (internal/msg): the app looks the code up in its
	// dictionary. Error and Line keep the Russian text for apps before the
	// codes and for the journal. The cores' raw errors and output have no
	// code.
	Code string         `json:"code,omitempty"`
	Args map[string]any `json:"args,omitempty"`
}

// withLine is e with Line saying m, and its code.
func (e Event) withLine(m msg.Msg) Event {
	e.Line, e.Code, e.Args = m.String(), m.Code, m.Args
	return e
}

// withError is e with Error saying m, and its code.
func (e Event) withError(m msg.Msg) Event {
	e.Error, e.Code, e.Args = m.String(), m.Code, m.Args
	return e
}

func fromSupervisor(e supervisor.Event) Event {
	out := Event{
		Time:      e.Time,
		Kind:      string(e.Kind),
		Core:      string(e.Core),
		From:      string(e.From),
		Reason:    string(e.Reason),
		LatencyMS: e.Latency.Milliseconds(),
		Line:      e.Line,
		Probe:     e.Probe,
	}
	if e.Err != nil {
		out.Error = e.Err.Error()
		// A failed check reads "нет ответа", not Go's "context deadline
		// exceeded" (netErrText); an error of another kind keeps its text.
		var health *supervisor.HealthError
		var deaf *supervisor.DeafError
		switch {
		case e.Kind == supervisor.EventHealth:
			out = out.withError(netErrText(e.Err))
		// A core dropped or restarted for its checks says why in the
		// app's language too, not in Go's English.
		case errors.As(e.Err, &health):
			out = out.withError(msg.New("core.health_failed", "n", health.Fails, "err", netErrText(health.Last)))
		case errors.As(e.Err, &deaf):
			out = out.withError(msg.New("core.deaf", "err", netErrText(deaf.Last)))
		}
	}
	if e.Kind == supervisor.EventLog {
		out.Source = string(e.Core)
	}
	if e.Kind == supervisor.EventState {
		// Core states are reported as "core" events so they are not confused
		// with the service state.
		out.Kind = "core-state"
		out.Reason = string(e.State)
	}
	return out
}

// redacted is e without secrets in what it says: Line, Error and the
// texts of Args.
func (e Event) redacted() Event {
	if e.Kind == kindTraffic {
		return e
	}
	e.Line, e.Error = redact.String(e.Line), redact.String(e.Error)
	if len(e.Args) > 0 {
		e.Args = redactArgs(e.Args)
	}
	return e
}

func redactArgs(args map[string]any) map[string]any {
	out := make(map[string]any, len(args))
	for k, v := range args {
		switch v := v.(type) {
		case string:
			out[k] = redact.String(v)
		case msg.Msg:
			v.Args = redactArgs(v.Args)
			out[k] = v
		default:
			out[k] = v
		}
	}
	return out
}

// hub fans events out to subscribers and keeps recent ones for late joiners,
// such as a UI opened after the connection was made.
type hub struct {
	mu     sync.Mutex
	subs   map[chan Event]struct{}
	recent []Event
	// traffic keeps the last traffic events apart from recent, where one
	// a second would push everything else out; enough for the UI's graph.
	traffic []Event
	// logs keeps the cores' and the TUN layer's output apart too: a verbose
	// journal prints hundreds of lines a minute, which pushed the
	// connection's own events (connected, the network, the session) out
	// of recent before a UI opened late could see them.
	logs []Event
	// hide, when set, takes what a locked subscription hides out of an
	// event (Service.hideEvent).
	hide func(Event) Event
}

const (
	hubReplay   = 300
	trafficKeep = 120
	logsKeep    = 500
	kindTraffic = "traffic"
)

func newHub() *hub { return &hub{subs: map[chan Event]struct{}{}} }

func (h *hub) publish(e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	// Every reader of the stream, the app's journal, any client of the
	// API and the service's log file, gets it without the secrets the
	// cores print now and then: a subscription's token, a user's UUID, a
	// password (redact).
	e = e.redacted()
	if h.hide != nil {
		e = h.hide(e)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if e.Kind == kindTraffic {
		h.traffic = append(h.traffic, e)
		if len(h.traffic) > trafficKeep {
			h.traffic = h.traffic[len(h.traffic)-trafficKeep:]
		}
	} else if e.Kind == "log" {
		h.logs = append(h.logs, e)
		if len(h.logs) > logsKeep {
			h.logs = h.logs[len(h.logs)-logsKeep:]
		}
	} else {
		h.recent = append(h.recent, e)
		if len(h.recent) > hubReplay {
			h.recent = h.recent[len(h.recent)-hubReplay:]
		}
	}
	for ch := range h.subs {
		select {
		case ch <- e:
		default: // a stalled subscriber loses events rather than blocking the engine
		}
	}
}

// clearTraffic forgets the graph of a connection that ended.
func (h *hub) clearTraffic() {
	h.mu.Lock()
	h.traffic = nil
	h.mu.Unlock()
}

// mergeByTime sends the events of lists, each in time order, in the order
// of their times; at the same time the earlier list goes first.
func mergeByTime(ch chan<- Event, lists ...[]Event) {
	at := make([]int, len(lists))
	for {
		best := -1
		for i, l := range lists {
			if at[i] < len(l) && (best < 0 || l[at[i]].Time.Before(lists[best][at[best]].Time)) {
				best = i
			}
		}
		if best < 0 {
			return
		}
		ch <- lists[best][at[best]]
		at[best]++
	}
}

// subscribe returns a channel of new events, optionally preceded by the
// recent ones, and a function that unsubscribes.
func (h *hub) subscribe(replay bool) (<-chan Event, func()) {
	ch := make(chan Event, 256+hubReplay+trafficKeep+logsKeep)
	h.mu.Lock()
	if replay {
		// The three are kept apart, each in its order; a late joiner gets
		// them as they happened.
		mergeByTime(ch, h.recent, h.logs, h.traffic)
	}
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}
