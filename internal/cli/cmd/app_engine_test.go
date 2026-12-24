package cmd

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// endedTraces answers how the Engine's last run ended, and nothing else.
type endedTraces struct {
	spec.EngineTraces
	stop spec.EngineStop
	ran  bool
	err  error
}

func (e endedTraces) LastStop() (spec.EngineStop, bool, error) { return e.stop, e.ran, e.err }

// The app says how the Engine stopped by its own record, and when only where
// that record holds the time it stopped: a run that ended without saying holds
// the time it started.
//
// What it costs when this fails: the app says the Engine was down since the
// time it started, or that it stopped for a reason nobody read.
func TestTheAppSaysHowTheEngineStopped(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	at := time.Date(2026, 12, 22, 11, 45, 0, 0, time.Local)
	for _, c := range []struct {
		e     endedTraces
		want  string
		known bool
	}{
		{endedTraces{ran: true, stop: spec.EngineStop{At: at, Reason: spec.EngineStopRested, After: "5m0s"}}, "It stopped by itself at 11:45, after 5 minutes with nothing to do.", true},
		{endedTraces{ran: true, stop: spec.EngineStop{At: at, Reason: spec.EngineStopCommand}}, "A command stopped it at 11:45.", true},
		{endedTraces{ran: true, stop: spec.EngineStop{At: at, Reason: spec.EngineStopCommand, Restart: true}}, "A restart stopped it at 11:45, and it has not come up again.", true},
		{endedTraces{ran: true, stop: spec.EngineStop{At: at.AddDate(0, 0, -1), Reason: spec.EngineStopFailed}}, "It failed at 21 Dec 11:45.", true},
		{endedTraces{ran: true, stop: spec.EngineStop{At: at}}, "It started at 11:45 and ended without saying why.", false},
		{endedTraces{err: errors.New("it holds no JSON")}, "How it stopped is unread: it holds no JSON.", false},
		{endedTraces{}, "", false},
	} {
		if says, when := howEnded(c.e, now); says != c.want || when.IsZero() == c.known {
			t.Errorf("the app says %q at %v, want %q, a time %v", says, when, c.want, c.known)
		}
	}
}
