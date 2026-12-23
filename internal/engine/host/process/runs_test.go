package process

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each start is one row of the machine's database, with no stop while it
// runs but when it was last up, and its stop says why: a signal, a person's command, a replaced
// program, nothing needing it or a failure.
//
// What it costs when this fails: nobody can tell when the Engine was down,
// or whether it was stopped or died.
func TestAStartAndItsStopAreKept(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		cause  error
		ends   bool
		ended  error
		reason string
	}{
		{name: "signal", ends: true, reason: spec.EngineStopSignal},
		{name: "replaced", ends: true, cause: spec.ErrEngineReplaced, reason: spec.EngineStopReplaced},
		{name: "rested", ends: true, cause: spec.ErrEngineRested, reason: spec.EngineStopRested},
		{name: "command", ends: true, cause: errStopTaken, reason: spec.EngineStopCommand},
		{name: "failed", ended: errors.New("the door broke"), reason: spec.EngineStopFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			kept := &machineDB{}
			now := at
			f := NewFleets(func() time.Time { return now })
			f.machine = kept
			ctx, end := context.WithCancelCause(t.Context())
			defer end(nil)
			seen, stopped, _ := f.recordsRun(ctx, Config{Machine: "box"}, func() time.Time { return now })
			want := spec.EngineRun{Machine: "box", StartedAt: at, StartedBy: spec.EngineStartedByHand, LastSeenAt: at}
			one := func() {
				t.Helper()
				got, err := kept.RunsOfEngine(t.Context(), "box")
				if err != nil || len(got) != 1 || got[0] != want {
					t.Errorf("kept %+v (%v), want %+v", got, err, want)
				}
			}
			one()
			now = at.Add(time.Minute)
			seen()
			want.LastSeenAt = now
			one()
			if tc.ends {
				end(tc.cause)
			}
			now = at.Add(time.Hour)
			stopped(tc.ended)
			want.LastSeenAt, want.StoppedAt, want.StopReason = now, now, tc.reason
			one()
		})
	}
}

// A run follows a stop of the Engine's own only where the last one says so
// and the same build made it: any other end, one unread and an upgrade read
// each fleet. What this run leaves names its build.
//
// What it costs when this fails: after a crash or an upgrade a fleet is not
// read until something moves, and an agent that fell meanwhile stays down.
func TestOnlyAStopOfItsOwnBySameBuildIsARest(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		last  spec.EngineStop
		ran   bool
		err   error
		rests bool
	}{
		{"rested", spec.EngineStop{At: at, Reason: spec.EngineStopRested, Build: "v1"}, true, nil, true},
		{"another build", spec.EngineStop{At: at, Reason: spec.EngineStopRested, Build: "v0"}, true, nil, false},
		{"a build unsaid", spec.EngineStop{At: at, Reason: spec.EngineStopRested}, true, nil, false},
		{"a person's stop", spec.EngineStop{At: at, Reason: spec.EngineStopCommand, Build: "v1"}, true, nil, false},
		{"a crash", spec.EngineStop{At: at, Build: "v1"}, true, nil, false},
		{"never ran", spec.EngineStop{}, false, nil, false},
		{"unread", spec.EngineStop{At: at, Reason: spec.EngineStopRested, Build: "v1"}, false, errors.New("torn"), false},
	} {
		var left spec.EngineStop
		f := NewFleets(time.Now)
		f.recordsRun(t.Context(), Config{Build: "v1", LastStop: func() (spec.EngineStop, bool, error) { return c.last, c.ran, c.err },
			Stopped: func(s spec.EngineStop) error { left = s; return nil }}, time.Now)
		if got := !f.restedAt.IsZero(); got != c.rests || c.rests && !f.restedAt.Equal(at) {
			t.Errorf("%s: rested at %s, want rested %v", c.name, f.restedAt, c.rests)
		}
		if left.Build != "v1" || left.Reason != "" {
			t.Errorf("%s: the run left %+v, want its build and no reason", c.name, left)
		}
	}
}
