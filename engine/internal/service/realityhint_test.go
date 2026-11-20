package service

import (
	"errors"
	"slices"
	"testing"
	"time"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/supervisor"
)

const realityLink = "vless://5f0d7c0e-3b7a-4a59-9a59-6d4f3c1b2a10@203.0.113.7:443?security=reality&pbk=jt2isneiTKPQOfk9z9ycRmUH03SGjFGEc2GlnB9r_DM&sni=www.example.com&fp=chrome&sid=ab&type=tcp&flow=xtls-rprx-vision#Reality"

// hintOf waits for the journal's word on REALITY, "" when none comes.
func hintOf(t *testing.T, events <-chan Event) string {
	t.Helper()
	deadline := time.After(time.Second)
	for {
		select {
		case e := <-events:
			if e.Kind == "action" && (e.Code == "core.reality_next" || e.Code == "core.reality_off") {
				return e.Code
			}
		case <-deadline:
			return ""
		}
	}
}

// sing-box or mihomo dropped on a REALITY server: the journal says once
// why (Xray's servers from 26.9 take REALITY from Xray alone), and that
// CoreShift goes on to Xray, or that Xray is to be turned on.
func TestRealityServerThatRefusesACoreSaysWhy(t *testing.T) {
	h := newHarness(t, nil)
	events, stop := h.svc.Subscribe(false)
	defer stop()
	if err := h.connect(t, realityLink); err != nil {
		t.Fatal(err)
	}
	failed := func(k core.Kind) {
		h.svc.onSupervisorEvent(supervisor.Event{Kind: supervisor.EventCoreFailed, Core: k, Reason: supervisor.ReasonStartFailed, Err: errors.New("reality verification failed")})
	}
	if chain := h.svc.sup.Status().Chain; !slices.Contains(chain, core.Xray) {
		t.Fatalf("chain %v: no Xray to go on to", chain)
	}
	failed(core.SingBox)
	if got := hintOf(t, events); got != "core.reality_next" {
		t.Fatalf("said %q, want core.reality_next", got)
	}
	// Once a connection.
	failed(core.Mihomo)
	if got := hintOf(t, events); got != "" {
		t.Errorf("said it again: %s", got)
	}
	// Xray itself failing says nothing of the sort.
	h2 := newHarness(t, nil)
	ev2, stop2 := h2.svc.Subscribe(false)
	defer stop2()
	if err := h2.connect(t, realityLink); err != nil {
		t.Fatal(err)
	}
	h2.svc.onSupervisorEvent(supervisor.Event{Kind: supervisor.EventCoreFailed, Core: core.Xray, Reason: supervisor.ReasonStartFailed, Err: errors.New("x")})
	if got := hintOf(t, ev2); got != "" {
		t.Errorf("Xray's failure said %s", got)
	}
}

// Not a REALITY server: nothing to say.
func TestOtherServerSaysNothingOfReality(t *testing.T) {
	h := newHarness(t, nil)
	events, stop := h.svc.Subscribe(false)
	defer stop()
	if err := h.connect(t, trojanLink); err != nil {
		t.Fatal(err)
	}
	h.svc.onSupervisorEvent(supervisor.Event{Kind: supervisor.EventCoreFailed, Core: core.SingBox, Reason: supervisor.ReasonStartFailed, Err: errors.New("x")})
	if got := hintOf(t, events); got != "" {
		t.Errorf("said %s", got)
	}
}
