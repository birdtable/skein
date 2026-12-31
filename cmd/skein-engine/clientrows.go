package main

import (
	"context"
	"slices"
	"sync"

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

// machineDatabase is the machine's database, its registry of projects kept in
// memory until a write or a restore moves it: every hook call looks one up.
type machineDatabase struct {
	*database

	mu       sync.Mutex
	projects []spec.ProjectEntry
	read     bool
	moved    int // counts the drops, so a read a write overtook is not kept
}

// Projects is the registry, by name.
func (m *machineDatabase) Projects(ctx context.Context) ([]spec.ProjectEntry, error) {
	m.mu.Lock()
	kept, read, moved := m.projects, m.read, m.moved
	m.mu.Unlock()
	if read {
		return slices.Clone(kept), nil
	}
	now, err := m.Client.Projects(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.moved == moved {
		m.projects, m.read = now, true
	}
	return slices.Clone(now), nil
}

// stored drops the registry once a write of it is stored, whether its caller
// still waited or not.
func (m *machineDatabase) stored(write string) {
	if write == "PutProject" || write == "ForgetProject" {
		m.drop()
	}
}

func (m *machineDatabase) drop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.projects, m.read = nil, false
	m.moved++
}

// holdsProjects is db as the machine's database, its registry of projects held
// as the one under state (spec.HoldProjectRows).
func holdsProjects(state string, db *database) *machineDatabase {
	m := &machineDatabase{database: db}
	db.Confirmed(m.stored)
	spec.HoldProjectRows(state, m)
	return m
}

// Reopen is the database's, the registry read again.
func (m *machineDatabase) Reopen() {
	m.drop()
	m.database.Reopen()
}

// FleetList is the list of the fleets the Engine owns.
func (m *machineDatabase) FleetList() spec.FleetList { return fleetList{m} }

type fleetList struct{ m *machineDatabase }

func (l fleetList) Read(ctx context.Context) ([]spec.Fleet, error) { return l.m.Client.FleetList(ctx) }

func (l fleetList) Hand(ctx context.Context, f spec.Fleet) (bool, error) {
	return l.m.HandFleet(ctx, f)
}

func (l fleetList) Take(ctx context.Context, name string) (bool, error) {
	return l.m.TakeFleet(ctx, name)
}
