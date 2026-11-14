package service

import (
	"strings"
	"testing"
	"time"
)

// A late joiner gets the events in the order they happened, though the hub
// keeps the output and the traffic apart.
func TestReplayInTimeOrder(t *testing.T) {
	h := newHub()
	t0 := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	h.publish(Event{Kind: "log", Line: "A", Time: t0})
	h.publish(Event{Kind: "state", State: Connected, Time: t0.Add(time.Second)})
	h.publish(Event{Kind: "traffic", Time: t0.Add(1500 * time.Millisecond)})
	h.publish(Event{Kind: "log", Line: "C", Time: t0.Add(2 * time.Second)})
	ch, unsub := h.subscribe(true)
	defer unsub()
	var got []string
	for range 4 {
		e := <-ch
		got = append(got, e.Kind+e.Line)
	}
	if want := "logA state traffic logC"; strings.Join(got, " ") != want {
		t.Errorf("replay = %v, want %s", got, want)
	}
}
