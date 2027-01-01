package main

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What the Engine's process and its door ask of a database beyond the ports
// they are handed it as, held here: one that lost a method would answer "this
// database keeps none" at its first call.
var (
	_ interface {
		spec.InboxRows
		spec.InboxFleetRows
		spec.NoteKeeper
		spec.ProbeRecord
		spec.LedgerRecorder
		spec.EngineEvents
		spec.Outbox
	} = (*fleetDatabase)(nil)
	_ interface {
		spec.BindingRows
		spec.BindingLister
		spec.FactRows
		spec.HoldRows
		spec.ConfigRows
		spec.LaunchRows
		spec.InstanceLister
		spec.Notices
		spec.HostTimers
		spec.DatabaseSchemaReader
	} = (*fleetDatabase)(nil)
	_ interface {
		process.MachineDatabase
		spec.DatabaseSizeReader
		spec.MachineEventSums
		spec.DatabaseSchemaReader
	} = (*machineDatabase)(nil)
)

// fleetDatabase is a fleet's database as the Engine writes to it: an agent's
// session's start goes in with the binding it makes, by the hook's rules and
// the process table's reading of liveness, decided here and not in the
// database (hooks.PutStart). Every other event goes in as it is. What is
// asked of it again and again is held (kept.go).
type fleetDatabase struct {
	*database
	kept kept
}

// asFleet is d as a fleet's database: one for as long as d is open, since
// what is held of it is dropped by the writes told to that one. It starts with
// nothing held: d may have been open since a close that left writes waiting,
// told of no move meanwhile.
func (d *database) asFleet() *fleetDatabase {
	d.mu.Lock()
	f := d.fleet
	if f == nil {
		f = &fleetDatabase{database: d}
		d.fleet = f
	}
	d.mu.Unlock()
	d.holds(f.kept.tables(), movedBy)
	d.dropHeld()
	return f
}

// PutEvent is the client's, and a start's with its binding.
func (f *fleetDatabase) PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	if hooks.Binds(e) {
		return hooks.PutStart(ctx, f.Client, e, payload, proc.Alive)
	}
	return f.Client.PutEvent(ctx, e, payload)
}

// PutEventLater is the client's; a start goes in as a request all the same,
// since its agent's next move waits for it.
func (f *fleetDatabase) PutEventLater(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	if hooks.Binds(e) {
		return hooks.PutStart(ctx, f.Client, e, payload, proc.Alive)
	}
	return f.Client.PutEventLater(ctx, e, payload)
}

// Together is how many of puts, from the first, go in as one write: those
// before the next start, which is a write of its own with its binding.
func (f *fleetDatabase) Together(puts []spec.EventPut) int {
	starts := slices.IndexFunc(puts, func(p spec.EventPut) bool { return hooks.Binds(p.Event) })
	switch starts {
	case -1:
		return len(puts)
	case 0:
		return 1
	}
	return starts
}
