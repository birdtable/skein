//go:build cgo

package main

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/database/upkeep"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hasDatabase is whether this build opens its databases: DuckDB needs cgo.
const hasDatabase = true

// databases opens the engine's databases in skein's state folder: the
// machine's and each fleet's, each through its one writer, on the share
// the machine file says as it opens (shares).
type databases struct{ dirs paths.Dirs }

// upkeeper is the care of those databases' files: the process's Copier,
// Restorer, Exports and Filer, and the upkeep's Sizer.
type upkeeper = upkeep.Databases

// upkeepOf is the upkeep of the databases under d, on the machine host.
func upkeepOf(d paths.Dirs, host string) upkeeper { return upkeeper{Dirs: d, Host: host} }

// The process asks its Databases for each of these as it starts, and one
// missing is read as none: a program that makes no backup.
var _ interface {
	process.Copier
	process.Restorer
	process.Exports
	process.Filer
	upkeep.Sizer
} = inProcess{}

func (b databases) Machine(ctx context.Context) (process.MachineDatabase, error) {
	_, share := shares(b.dirs, "")
	return store.OpenMachineWriterOn(ctx, b.dirs, share)
}

// Fleet opens name's database through its one writer, which keeps each
// session's start as its agent's binding as it takes the start's event in,
// by the hook's rules and the process table's reading of liveness.
func (b databases) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	share, _ := shares(b.dirs, name)
	w, err := store.OpenFleetWriterOn(ctx, b.dirs, name, share)
	if err != nil {
		return nil, err
	}
	w.BindStarts(func(e spec.SpoolEvent, old spec.Binding, err error) (spec.Binding, bool, string) {
		return hooks.BindAtStart(e, old, err, proc.Alive)
	})
	return w, nil
}

// shares is [store]'s threads, memory and machine_memory as the machine
// file under d says them now: the share fleet's database ("" for none) and
// the machine's are opened on, the defaults without a file or with one that
// does not read, which the Engine's other reads of it say. A bound the file
// leaves unset fits the database's file as it is now (spec's Fit), so a
// database opened again, after its idle close, takes a change to the file
// and the size it grew to.
func shares(d paths.Dirs, fleet string) (fl, mach spec.DatabaseShare) {
	var c roster.Machine
	if path, err := d.MachineFile(); err == nil {
		if read, err := rostertree.ReadMachine(path); err == nil {
			c = read
		}
	}
	return c.SizedShares(sizeOf(d.FleetDatabase, fleet), sizeOf(func(string) (string, error) { return d.MachineDatabase() }, "machine"))
}

// sizeOf is the bytes on disk of the database at at(name), 0 for no name,
// a database not made yet, or a size that does not read: Fit's floor.
func sizeOf(at func(string) (string, error), name string) int64 {
	if name == "" {
		return 0
	}
	p, err := at(name)
	if err != nil {
		return 0
	}
	n, err := store.FileSize(p)
	if err != nil {
		return 0
	}
	return n
}

// Has is whether name's database was made.
func (b databases) Has(name string) (bool, error) {
	return store.HasFleet(b.dirs, name)
}
