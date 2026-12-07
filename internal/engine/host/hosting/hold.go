package hosting

// The starts this Host holds: those it accepted and has no place, memory or
// login for yet. They are rows of host_queue, so they are still there when
// the Engine starts again.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Hold is a spec.HostHolder. A start of r that waits for a place, memory or
// a login is one row, which keeps the time it was first held, and its queue
// row says the Host holds it. A held start that r started, or that a whole
// round no longer names, ends: its queue row is done and its row goes. One
// still held back for something else, and any of a round that did not read
// everything, stays as it is. A write that fails does not stop the rest, and
// the next round makes it again.
func Hold(ctx context.Context, q spec.EngineHostQueue, r spec.HostRound) error {
	rows, err := q.HeldStarts(ctx, r.Project, r.Machine)
	if err != nil {
		return err
	}
	held := make(map[string]spec.HostQueued, len(rows))
	for _, h := range rows {
		held[h.Agent] = h
	}
	// the queue row first: a row left here is how a failed end is retried
	end := func(agent string) error {
		if err := q.DoneQueued(ctx, r.Project, agent); err != nil {
			return err
		}
		return q.DropStart(ctx, r.Project, r.Machine, agent)
	}
	var failed []error
	named := make(map[string]bool, len(r.Starts))
	for _, s := range r.Starts {
		named[s.Agent] = true
		was, is := held[s.Agent]
		switch {
		case s.Started && is:
			failed = append(failed, end(s.Agent))
		case !s.Started && s.WaitsFor != "":
			failed = append(failed, keep(ctx, q, r, was, s))
		}
	}
	if r.Whole {
		for _, h := range rows {
			if !named[h.Agent] {
				failed = append(failed, end(h.Agent))
			}
		}
	}
	return errors.Join(failed...)
}

// keep writes s over was, the row held for its agent, where it says anything
// new, and marks its queue row held.
func keep(ctx context.Context, q spec.EngineHostQueue, r spec.HostRound, was spec.HostQueued, s spec.HostWaiting) error {
	if was.WaitsFor != s.WaitsFor || was.Reason != s.Reason {
		err := q.HoldStart(ctx, spec.HostQueued{Project: r.Project, Machine: r.Machine, Agent: s.Agent,
			WaitsFor: s.WaitsFor, Reason: s.Reason, Since: r.At})
		if err != nil {
			return err
		}
	}
	return q.HoldQueued(ctx, r.Project, s.Agent, r.Machine)
}
