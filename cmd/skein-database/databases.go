//go:build cgo

package main

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/database/upkeep"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Open opens the machine's database, made where it is not there, or a
// fleet's that is there: making one is Make's.
func (d databases) Open(ctx context.Context, name string) (io.Closer, error) {
	fleet, isFleet := strings.CutPrefix(name, "fleet-")
	if !isFleet {
		w, err := store.OpenMachineWriterOn(ctx, d.dirs, shareOf(d.options.machine, spec.MachineShare(), sizeOf(d.dirs.MachineDatabase())))
		if err != nil { // not a nil *Writer in an io.Closer
			return nil, err
		}
		w.TellSlow(d.slow(name))
		return w, nil
	}
	has, err := store.HasFleet(d.dirs, fleet)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, process.ErrNoDatabase
	}
	return d.fleet(ctx, fleet)
}

// Make is Open, with a fleet's database made where there is none.
func (d databases) Make(ctx context.Context, name string) (io.Closer, error) {
	if fleet, ok := strings.CutPrefix(name, "fleet-"); ok {
		return d.fleet(ctx, fleet)
	}
	return d.Open(ctx, name)
}

func (d databases) fleet(ctx context.Context, fleet string) (io.Closer, error) {
	w, err := store.OpenFleetWriterOn(ctx, d.dirs, fleet, shareOf(d.options.fleet, spec.FleetShare(), sizeOf(d.dirs.FleetDatabase(fleet))))
	if err != nil {
		return nil, err
	}
	w.TellSlow(d.slow("fleet-" + fleet))
	return w, nil
}

// slow says each write that held database's writer too long, since every
// message behind it waited as long.
func (d databases) slow(database string) func(what string, took time.Duration) {
	return func(what string, took time.Duration) {
		d.say("%s's writer was held %s by %s", database, took.Round(time.Millisecond), what)
	}
}

// disk is what the upkeep reaches those databases' files through, on the
// machine host.
func (d databases) disk(host string) upkeep.Disk {
	return upkeep.Databases{Dirs: d.dirs, Host: host, By: spec.DatabaseProgram}
}

// sizeOf is the size a share grows from: 0, the floor, where it can't be read.
func sizeOf(path string, err error) int64 {
	if err != nil {
		return 0
	}
	n, err := store.FileSize(path)
	if err != nil {
		return 0
	}
	return n
}
