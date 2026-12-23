package main

// The block of a job's signals, and this program as the step that sets it.
// It is here and not in cmd/internal/wire, which skein-engine links too: the
// Engine runs no job. The block is built raw, with no edges.Wrap: it becomes
// the job's command, and what it could not set is on skein job's stderr, in
// the slot and in the take's ledger line.

import (
	"errors"
	"os"

	"github.com/birdtable/go-proc/sandbox"

	"github.com/birdtable/skein/internal/adapters/signalblock"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	// A system that has no block at all registers none.
	if _, err := sandbox.CheckSignals(); errors.Is(err, sandbox.ErrNoSystem) {
		return
	}
	self, err := os.Executable()
	b := signalblock.Block{Run: sandbox.RunSignals, None: sandbox.ErrNoBlock, Step: []string{self, names.Confine}, StepErr: err,
		Can:  func() error { _, err := sandbox.CheckSignals(); return err },
		Also: "starts a sandbox of its own or runs as another user (ps)"}
	// Where the block is the kernel's and no program of the system's own, a
	// host may not give it, and a job there runs unheld.
	if len(sandbox.Programs()) == 0 {
		b.Optional, b.Also = true, "needs to run as another user (sudo)"
	}
	if err := spec.Wired.SetSignalBlock(b); err != nil {
		panic(err)
	}
}
