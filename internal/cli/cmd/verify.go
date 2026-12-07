package cmd

// skein verify: a fleet's ledger, as skein-engine keeps it in the fleet's
// database, checked chain by chain, each machine's on its own, by the
// ledger's own check. It asks the Engine through its socket and never
// opens the database itself; it reads only.

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/app/ledgercheck"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineLedger is the client of skein-engine's ledger read in a state
// folder, nil where none is wired.
var EngineLedger func(state string) spec.EngineLedger //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// VerifyOptions are skein verify's: the roster, and the one machine whose
// chain to check, every machine's where it is "".
type VerifyOptions struct {
	File    string
	Machine string
	JSON    bool
}

// Verify checks the fleet's ledger as skein-engine keeps it: a line a
// machine, whole with its line count and head, or the line that breaks it.
// Exits 0 when every chain holds, 1 when one breaks, and 4 when the Engine
// could not be read.
func Verify(ctx context.Context, d paths.Dirs, o VerifyOptions) int {
	f, code := load(d, o.File)
	if f == nil {
		return code
	}
	if EngineLedger == nil || d.State == "" {
		return ending.As(ending.NotReady, ui.Die("this skein has no client of skein-engine, so %s's ledger can't be read", f.Project))
	}
	chains, err := ledgercheck.Check(ctx, woke(ctx, d, f.Project, f.Project+"'s ledger is not read", EngineLedger(d.State)), f.Project, o.Machine)
	if errors.Is(err, spec.ErrEngineDown) {
		return ending.As(ending.NotReady, ui.Die("skein-engine is not running, so %s's ledger can't be read: %s starts it", f.Project, names.Expand(names.Tool+" engine {start} --apply")))
	}
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%s's ledger could not be read from skein-engine: %v", f.Project, err))
	}
	rep := ledgercheck.Summary(f.Project, chains)
	if !o.JSON {
		sayChains(rep)
	} else if c := printJSON(rep); c != 0 {
		return c
	}
	if rep.Broken() {
		return ending.Code(ending.Failed)
	}
	return 0
}

// sayChains says each chain in rep: whole with its lines and head, or the
// line that breaks it.
func sayChains(rep ledgercheck.Report) {
	if len(rep.Chains) == 0 {
		con.Info("%s's ledger in skein-engine holds no line", rep.Project)
	}
	for _, c := range rep.Chains {
		if b := c.Breaks; b != nil {
			con.Info("%s", con.Bad(fmt.Sprintf("%s on %s: the chain breaks at line %d, seq %d: its %s does not hold", rep.Project, c.Machine, b.Line, b.Seq, b.Kind)))
			continue
		}
		con.Info("%s", con.Good(fmt.Sprintf("%s on %s: %s, the chain whole, head %s", rep.Project, c.Machine, plural(c.Lines, "line", "lines"), shortHash(c.Head))))
	}
}
