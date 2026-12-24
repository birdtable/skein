package process

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// recordsRun writes this start into the machine's database and returns
// seen, which writes there that the engine is still up, and stopped, which
// writes its stop, told the error Run ends on. The two are never called at
// once. Between them fl.leavesEnding leaves, for the command that waits on
// the stop, which workers it still waits for. A write that fails is said and stops nothing, and an engine with no
// machine's name or database writes none. leaves keeps only the stop a client
// reads, for an end given up on as it waited for cut, is whether that end was
// asked for, and touches no database (endwhole.go).
func (f *Fleets) recordsRun(ctx context.Context, c Config, now func() time.Time) (seen func(), stopped func(ended error), leaves func(ended error, cut string) (asked bool)) {
	at := func() time.Time { return now().UTC().Truncate(time.Microsecond) }
	run := spec.EngineRun{Machine: c.Machine, StartedAt: at(), StartedBy: cmp.Or(c.StartedBy, spec.EngineStartedByHand)}
	run.LastSeenAt = run.StartedAt
	// written even when ctx has ended, which is how a signal stops the engine
	put := func(r spec.EngineRun) {
		f.mu.Lock()
		db, ok := f.machine.(spec.EngineRuns)
		f.mu.Unlock()
		if !ok || r.Machine == "" {
			return
		}
		if err := db.PutEngineRun(context.WithoutCancel(ctx), r); err != nil {
			said(c.Say)("%v", err)
		}
	}
	left := func(s spec.EngineStop) {
		if c.Stopped == nil {
			return
		}
		s.Build = c.Build
		if err := c.Stopped(s); err != nil {
			said(c.Say)("%v", err)
		}
	}
	put(run)
	f.restedAt = rested(c)
	left(spec.EngineStop{At: run.StartedAt})
	f.leavesEnding = func(fleets []string, within time.Duration) {
		left(spec.EngineStop{At: run.StartedAt, Ending: fleets, Within: within})
	}
	seen = func() {
		run.LastSeenAt = at()
		put(run)
	}
	return seen, func(ended error) {
			run.StoppedAt = at()
			run.LastSeenAt = run.StoppedAt
			run.StopReason = stopReason(ctx, ended)
			put(run)
			left(lastStop(c, run))
		}, func(ended error, cut string) bool {
			last := lastStop(c, spec.EngineRun{StoppedAt: at(), StopReason: stopReason(ctx, ended)})
			last.Cut = cut
			if ended != nil && spec.AskedStop(last.Reason) {
				last.Error = ended.Error()
			}
			left(last)
			return spec.AskedStop(last.Reason)
		}
}

// lastStop is how run ended, as a client reads it with the engine down.
func lastStop(c Config, run spec.EngineRun) spec.EngineStop {
	last := spec.EngineStop{At: run.StoppedAt, Reason: run.StopReason}
	if last.Reason == spec.EngineStopRested && c.RestAfter != nil {
		last.After = c.RestAfter().String()
	}
	return last
}

// stopReason is why a run in ctx that ended on the error ended stopped.
func stopReason(ctx context.Context, ended error) string {
	switch {
	case errors.Is(context.Cause(ctx), spec.ErrEngineReplaced):
		return spec.EngineStopReplaced
	case errors.Is(context.Cause(ctx), spec.ErrEngineRested):
		return spec.EngineStopRested
	case errors.Is(context.Cause(ctx), errStopTaken):
		return spec.EngineStopCommand
	case ctx.Err() != nil:
		return spec.EngineStopSignal
	case ended != nil:
		return spec.EngineStopFailed
	default: // ctx is whole and nothing failed: the door was told to stop
		return spec.EngineStopCommand
	}
}

// rested is when the run before this one stopped by itself, and zero where
// it ended in another way, another build ran it, or how it ended is unread:
// what moved since is then not known, and each fleet is read.
func rested(c Config) time.Time {
	if c.LastStop == nil {
		return time.Time{}
	}
	last, ran, err := c.LastStop()
	switch {
	case err != nil:
		said(c.Say)("%v; every fleet is read as after a crash", err)
		return time.Time{}
	case !ran || last.Reason != spec.EngineStopRested || c.Build == "" || last.Build != c.Build:
		return time.Time{}
	}
	return last.At
}
