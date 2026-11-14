package service

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"coreshift/engine/internal/supervisor"
)

// Every core ran and passed nothing: when the server takes a handshake from
// here all the same, the failure says so, and the app tells a stale key
// from a server that is down. Other failures say nothing of the server.
func TestFailedChainSaysWhenTheServerAnswers(t *testing.T) {
	health := fmt.Errorf("%w: xray: health check failed: EOF; sing-box: health check failed: EOF", supervisor.ErrChainExhausted)
	crashed := fmt.Errorf("%w: xray: exit status 1; sing-box: exit status 1", supervisor.ErrChainExhausted)
	for _, c := range []struct {
		name    string
		answers bool
		err     error
		want    bool
	}{
		{"the server answers, the cores pass nothing", true, health, true},
		{"the server is down", false, health, false},
		{"the cores would not start", true, crashed, false},
		{"another failure", true, errors.New("start TUN layer: access denied"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			up := []string{}
			if c.answers {
				up = append(up, "203.0.113.5:443")
			}
			h := newHarness(t, func(cfg *Config) { network(false, up...)(cfg, nil) })
			if err := h.connect(t, trojanLink); err != nil {
				t.Fatal(err)
			}
			got := h.svc.withServerVerdict(c.err)
			if has := strings.Contains(got.Error(), serverAnswersNote); has != c.want {
				t.Errorf("error = %q, the note: %v, want %v", got, has, c.want)
			}
			if !strings.HasPrefix(got.Error(), c.err.Error()) || errors.Is(c.err, supervisor.ErrChainExhausted) != errors.Is(got, supervisor.ErrChainExhausted) {
				t.Errorf("error = %q: the cause must stay", got)
			}
		})
	}
}
