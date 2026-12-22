package spec

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Who started a run of skein-engine: engine_runs.started_by. The login
// unit says it did through EngineServiceEnv; a start without it was run by
// hand.
const (
	EngineStartedByService = "service"
	EngineStartedByHand    = "hand"
	EngineServiceEnv       = "SKEIN_ENGINE_UNIT"
)

// Why a run of skein-engine stopped: engine_runs.stop_reason.
const (
	EngineStopSignal   = "signal"
	EngineStopCommand  = "command"
	EngineStopReplaced = "replaced"
	EngineStopFailed   = "failed"
	EngineStopRested   = "rested" // by itself: nothing had needed it for a whole grace
)

// ErrEngineReplaced is the cause a program ends skein-engine's context
// with when a program it runs was replaced, so its run says so.
var ErrEngineReplaced = errors.New("a program it runs was replaced")

// ErrEngineRested is the cause skein-engine ends its own run with once
// nothing has needed it for a whole grace.
var ErrEngineRested = errors.New("nothing needs the Engine")

// An EngineRun is one start of skein-engine on a machine, a row of the
// record's engine_runs. StoppedAt is zero and StopReason "" until it stops;
// a run before the latest that has neither ended with no chance to say so,
// some time after LastSeenAt, which a running engine writes again at each
// beat.
type EngineRun struct {
	Machine    string
	StartedAt  time.Time
	StartedBy  string
	LastSeenAt time.Time
	StoppedAt  time.Time
	StopReason string
}

// Check is r as the record would keep it, or ErrRefusedRow saying why not.
func (r EngineRun) Check() error {
	switch {
	case r.Machine == "" || r.StartedAt.IsZero() || r.LastSeenAt.IsZero():
		return fmt.Errorf("%w: a run names its machine, when it started and when it was last up: %+v", ErrRefusedRow, r)
	case r.StartedBy != EngineStartedByService && r.StartedBy != EngineStartedByHand:
		return fmt.Errorf("%w: a run is started by the service or by hand, not %q", ErrRefusedRow, r.StartedBy)
	case r.StoppedAt.IsZero() != (r.StopReason == ""):
		return fmt.Errorf("%w: a stop has both when and why: %+v", ErrRefusedRow, r)
	}
	switch r.StopReason {
	case "", EngineStopSignal, EngineStopCommand, EngineStopReplaced, EngineStopFailed, EngineStopRested:
		return nil
	}
	return fmt.Errorf("%w: a run does not stop for %q", ErrRefusedRow, r.StopReason)
}

// EngineRuns is the runs of skein-engine, kept in the machine's database.
// PutEngineRun writes the row of r's machine and start, and over one kept
// already only when it was last up and its stop; RunsOfEngine is the machine's runs, the oldest
// first.
type EngineRuns interface { //nolint:iface // port: the store implements it and the Host calls it, outside this package
	PutEngineRun(ctx context.Context, r EngineRun) error
	RunsOfEngine(ctx context.Context, machine string) ([]EngineRun, error)
}
