package main

// The block of a job's signals, and this program as the step that sets it.
// Built on macOS alone: on Linux go-proc's sandbox links libcap/psx, which
// is C code in a build with cgo, and the client holds none (task hook-gate).
// It is here and not in cmd/internal/wire, which skein-engine links too: the
// Engine runs no job. The block is built raw, with no edges.Wrap: it becomes
// the job's command, and what it could not set is on skein job's stderr, in
// the slot and in the take's ledger line.

import (
	"os"

	"github.com/birdtable/go-proc/sandbox"

	"github.com/birdtable/skein/internal/adapters/signalblock"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	self, err := os.Executable()
	b := signalblock.Block{Run: sandbox.RunSignals, None: sandbox.ErrNoBlock, Step: []string{self, names.Confine}, StepErr: err,
		Can: func() error { _, err := sandbox.CheckSignals(); return err }}
	if err := spec.Wired.SetSignalBlock(b); err != nil {
		panic(err)
	}
}
