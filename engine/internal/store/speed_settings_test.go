package store

import "testing"

// The node list's speed test: the full one by default, 5 s a phase; a file
// saved before the settings gets the same; anything else is refused.
func TestSpeedSettings(t *testing.T) {
	if c := Defaults().Cores; c.SpeedMode != SpeedFull || c.SpeedSeconds != DefaultSpeedSeconds || c.SpeedNoAsk {
		t.Errorf("defaults: %q %d %v", c.SpeedMode, c.SpeedSeconds, c.SpeedNoAsk)
	}
	old := Defaults()
	old.Cores.SpeedMode, old.Cores.SpeedSeconds = "", 0
	if n, err := old.normalize(); err != nil || n.Cores.SpeedMode != SpeedFull || n.Cores.SpeedSeconds != DefaultSpeedSeconds {
		t.Errorf("an old file: %q %d %v", n.Cores.SpeedMode, n.Cores.SpeedSeconds, err)
	}
	for _, m := range SpeedModes {
		s := Defaults()
		s.Cores.SpeedMode = " " + m + " "
		if n, err := s.normalize(); err != nil || n.Cores.SpeedMode != m {
			t.Errorf("%q: %q %v", m, n.Cores.SpeedMode, err)
		}
	}
	bad := Defaults()
	bad.Cores.SpeedMode = "turbo"
	if _, err := bad.normalize(); err == nil {
		t.Error("an unknown mode was taken")
	}
	bad = Defaults()
	bad.Cores.SpeedSeconds = 7
	if _, err := bad.normalize(); err == nil {
		t.Error("7 s was taken")
	}
}
