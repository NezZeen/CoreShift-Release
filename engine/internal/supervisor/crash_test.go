package supervisor

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"coreshift/engine/internal/core"
)

// A core that keeps exiting is started again crashRestarts times, each
// after a longer pause, and only then dropped for the next core.
func TestCrashingCoreIsRestartedThenDropped(t *testing.T) {
	t.Setenv("FAKECORE_XRAY", "crash-after:300ms")
	h := newHarness(t, nil)
	connect(t, h, trojanLink)
	var at []time.Time
	for i := 0; i < crashRestarts; i++ {
		e := h.waitFor(t, "a restart of the crashed core", 10*time.Second, func(e Event) bool {
			return e.Kind == EventRestart || e.Kind == EventSwap
		})
		if e.Kind != EventRestart || e.Core != core.Xray || e.Reason != ReasonExited || !strings.Contains(e.Err.Error(), "simulated crash") {
			t.Fatalf("restart %d: event %+v", i+1, e)
		}
		at = append(at, e.Time)
	}
	e := h.waitFor(t, "a swap after crashing again", 10*time.Second, func(e Event) bool {
		return e.Kind == EventRestart || e.Kind == EventSwap
	})
	if e.Kind != EventSwap || e.Core != core.SingBox || e.Reason != ReasonExited {
		t.Fatalf("after %d restarts: event %+v", crashRestarts, e)
	}
	// Each crash comes 300ms after a start, which waited out the pause:
	// the second pause is twice the first.
	if d := at[1].Sub(at[0]); d < crashRestartDelay+300*time.Millisecond {
		t.Errorf("restarts %v apart", d)
	}
	if d := e.Time.Sub(at[1]); d < 2*crashRestartDelay+300*time.Millisecond {
		t.Errorf("the last restart %v before the swap", d)
	}
	if st := h.s.Status(); st.Core != core.SingBox || !strings.Contains(st.Failed[core.Xray], "simulated crash") {
		t.Errorf("status = %+v", st)
	}
}

// A single crash of the core chosen by hand no longer ends the connection:
// it is started again and serves on.
func TestManualCoreSurvivesOneCrash(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "crashed")
	t.Setenv("FAKECORE_XRAY", "crash-once-after:400ms:"+marker)
	h := newHarness(t, func(c *Config) { c.Mode, c.ManualCore = Manual, core.Xray })
	connect(t, h, trojanLink)
	h.waitFor(t, "a restart", 10*time.Second, func(e Event) bool { return e.Kind == EventRestart && e.Reason == ReasonExited })
	h.waitFor(t, "connected again", 10*time.Second, func(e Event) bool { return e.Kind == EventState && e.State == Connected })
	time.Sleep(time.Second)
	for _, e := range h.drain() {
		if e.Kind == EventState && e.State == Failed || e.Kind == EventCoreFailed {
			t.Errorf("event %+v", e)
		}
	}
	if st := h.s.Status(); st.State != Connected || st.Core != core.Xray {
		t.Errorf("status = %+v", st)
	}
	if _, ok := h.s.CoreListen(); !ok {
		t.Error("no core serves")
	}
}

// Disconnect during the pause before a restart ends it at once, without
// starting the core.
func TestDisconnectDuringCrashPause(t *testing.T) {
	t.Setenv("FAKECORE_XRAY", "crash-after:300ms")
	h := newHarness(t, func(c *Config) { c.Mode, c.ManualCore = Manual, core.Xray })
	connect(t, h, trojanLink)
	h.waitFor(t, "a restart", 10*time.Second, func(e Event) bool { return e.Kind == EventRestart })
	start := time.Now()
	h.s.Disconnect()
	if d := time.Since(start); d > crashRestartDelay+time.Second {
		t.Errorf("Disconnect took %v", d)
	}
	if st := h.s.Status(); st.State != Idle {
		t.Errorf("status = %+v", st)
	}
}

func TestCrashRestartBudget(t *testing.T) {
	crashes := map[core.Kind][]time.Time{}
	now := time.Now()
	var waits []time.Duration
	for i := 0; i < crashRestarts; i++ {
		d, ok := crashRestart(crashes, core.Xray, now)
		if !ok {
			t.Fatalf("restart %d refused", i+1)
		}
		waits = append(waits, d)
	}
	if waits[0] != crashRestartDelay || waits[1] != 2*crashRestartDelay {
		t.Errorf("pauses %v", waits)
	}
	if _, ok := crashRestart(crashes, core.Xray, now.Add(time.Minute)); ok {
		t.Error("a third crash within the window restarted")
	}
	// Another core has its own budget.
	if _, ok := crashRestart(crashes, core.SingBox, now); !ok {
		t.Error("sing-box refused")
	}
	// Long after, the crashes are forgotten: the first pause again.
	if d, ok := crashRestart(crashes, core.Xray, now.Add(crashRestartWindow+time.Minute)); !ok || d != crashRestartDelay {
		t.Errorf("after the window: %v %v", d, ok)
	}
}

// A primary core that passes its probe and crashes soon after is taken
// back less and less often, not every ReturnToPrimaryAfter for ever.
func TestFlappingPrimaryReturnsLessOften(t *testing.T) {
	t.Setenv("FAKECORE_XRAY", "crash-after:600ms")
	const after = 300 * time.Millisecond
	h := newHarness(t, func(c *Config) { c.ReturnToPrimaryAfter = after })
	connect(t, h, trojanLink)
	var left time.Time
	var gaps []time.Duration
	for len(gaps) < 3 {
		e := h.waitFor(t, "a swap", 20*time.Second, func(e Event) bool { return e.Kind == EventSwap })
		switch {
		case e.Core == core.SingBox && e.From == core.Xray:
			left = e.Time
		case e.Core == core.Xray && e.Reason == ReasonReturn && !left.IsZero():
			gaps = append(gaps, e.Time.Sub(left))
		}
	}
	// The first return is the first: after ReturnToPrimaryAfter.
	for i, g := range gaps {
		if want := after << i; g < want {
			t.Errorf("return %d came %v after the primary failed, want at least %v (all: %v)", i+1, g, want, gaps)
		}
	}
}

func TestReturnBackoff(t *testing.T) {
	const stable = 30 * time.Minute
	b := 0
	for i := 1; i <= maxReturnBackoff+2; i++ {
		b = returnBackoff(b, time.Minute, stable)
		if want := min(i, maxReturnBackoff); b != want {
			t.Fatalf("after %d quick failures: %d, want %d", i, b, want)
		}
	}
	if b = returnBackoff(b, stable, stable); b != 0 {
		t.Errorf("after a long run: %d", b)
	}
}

// With fragmentation on, a node with a ClientHello to split is not given
// to mihomo, which cannot split it; a core chosen by hand is still used.
func TestChainWithFragment(t *testing.T) {
	bins := map[core.Kind]string{core.Xray: "x", core.SingBox: "s", core.Mihomo: "m"}
	n := mustNode(t, trojanLink)
	c := Config{Binaries: bins, Fragment: true}.withDefaults()
	if chain, err := c.chain(&n); err != nil || !slices.Equal(chain, []core.Kind{core.Xray, core.SingBox}) {
		t.Errorf("auto: %v %v", chain, err)
	}
	c.Mode, c.ManualCore = Manual, core.Mihomo
	if chain, err := c.chain(&n); err != nil || !slices.Equal(chain, []core.Kind{core.Mihomo}) {
		t.Errorf("manual mihomo: %v %v", chain, err)
	}
}

// Only missing cores switched on: the error says so, not that the node is
// at fault, and names them.
func TestChainWithOnlyMissingCores(t *testing.T) {
	n := mustNode(t, trojanLink)
	c := Config{Binaries: map[core.Kind]string{core.Xray: "x"}, Priority: []core.Kind{core.Mihomo, core.SingBox}}.withDefaults()
	_, err := c.chain(&n)
	if !errors.Is(err, ErrNoCore) || err.Error() != "no installed core supports this node: none of the switched-on cores (mihomo, sing-box) is installed" {
		t.Errorf("err = %v", err)
	}
}
