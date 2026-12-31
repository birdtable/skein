//go:build cgo

package main

import (
	"context"
	"io"
	"strings"

	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/database/upkeep"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Open opens the machine's database, made where it is not there, or a
// fleet's that is there: making one is a setup's.
func (d databases) Open(ctx context.Context, name string) (io.Closer, error) {
	fleet, isFleet := strings.CutPrefix(name, "fleet-")
	if !isFleet {
		w, err := store.OpenMachineWriterOn(ctx, d.dirs, shareOf(d.options.machine, spec.MachineShare(), sizeOf(d.dirs.MachineDatabase())))
		if err != nil { // not a nil *Writer in an io.Closer
			return nil, err
		}
		return w, nil
	}
	has, err := store.HasFleet(d.dirs, fleet)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, process.ErrNoDatabase
	}
	w, err := store.OpenFleetWriterOn(ctx, d.dirs, fleet, shareOf(d.options.fleet, spec.FleetShare(), sizeOf(d.dirs.FleetDatabase(fleet))))
	if err != nil {
		return nil, err
	}
	return w, nil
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
