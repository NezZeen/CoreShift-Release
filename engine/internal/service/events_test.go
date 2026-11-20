package service

import (
	"context"
	"errors"
	"testing"

	"coreshift/engine/internal/core"
	"coreshift/engine/internal/supervisor"
)

// A core dropped for its checks, or restarted as hung, says why with a
// code the app words in its own language: not Go's English, which the
// Russian journal showed as it was.
func TestDroppedCoreSaysWhyWithACode(t *testing.T) {
	for _, c := range []struct {
		e    supervisor.Event
		code string
		text string
	}{
		{supervisor.Event{Kind: supervisor.EventCoreFailed, Core: core.Xray, Reason: supervisor.ReasonHealth,
			Err: &supervisor.HealthError{Fails: 3, Last: context.DeadlineExceeded}},
			"core.health_failed", "проверка связи не прошла 3 раза подряд: нет ответа"},
		{supervisor.Event{Kind: supervisor.EventRestart, Core: core.Xray, Reason: supervisor.ReasonHung,
			Err: &supervisor.DeafError{Listen: "127.0.0.1:1", Last: errors.New("connection refused")}},
			"core.deaf", "ядро перестало принимать соединения; последняя проверка: соединение отклонено"},
	} {
		got := fromSupervisor(c.e)
		if got.Code != c.code || got.Error != c.text {
			t.Errorf("%s: code %q, error %q; want %q, %q", c.code, got.Code, got.Error, c.code, c.text)
		}
	}
	// Another error is passed on as it is, with no code.
	got := fromSupervisor(supervisor.Event{Kind: supervisor.EventCoreFailed, Core: core.Xray, Reason: supervisor.ReasonStartFailed, Err: errors.New("bad config")})
	if got.Code != "" || got.Error != "bad config" {
		t.Errorf("start failure: %+v", got)
	}
}
