package root

// The process table, which the launch check reaches through
// spec.WiredProcesses and cmd/skein's wire_proc.go registers: the machine's
// own, but for its claude command lines, which no test reads (a loaded
// machine's take seconds, and a claude of the person's own is none of the
// test's). No claude runs in a test's world.

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-204)
	spec.RegisterProcesses(noClaude{})
}

// noClaude is the machine's process table with no claude in its command
// lines.
type noClaude struct{ proc.Reader }

// Args is no claude running.
func (noClaude) Args(context.Context, string) ([]spec.ProcArgs, error) {
	return nil, nil
}
