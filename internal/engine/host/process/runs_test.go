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
		{name: "command", reason: spec.EngineStopCommand},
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
			seen, stopped := f.recordsRun(ctx, Config{Machine: "box"}, func() time.Time { return now })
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
