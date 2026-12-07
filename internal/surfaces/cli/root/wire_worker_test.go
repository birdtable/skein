package root

// The Engine's list and workers, as cmd/skein's wire_engine.go hands them
// in.

import (
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	cmd.Engine = spec.Engine{List: worker.At, Run: worker.Run}
}
