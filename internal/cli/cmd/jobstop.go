package cmd

// skein job stop: an agent ends its own runs, a person any run.

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// JobStop stops the caller's runs of name's job, or every job's (jobs.StopRuns).
func JobStop(d paths.Dirs, name string, apply bool) int {
	who := jobs.Caller(os.Getenv)                                          //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	lines, err := jobs.StopRuns(context.Background(), d, name, who, apply) //nolint:forbidigo // the command has no context of its own, as on main (the line only takes the run's Dirs)
	for _, l := range lines {
		con.Info("%s", l)
	}
	switch {
	case errors.Is(err, jobs.ErrMachine):
		return ending.As(ending.NotReady, ui.Die("%v", err))
	case errors.Is(err, jobs.ErrSessionID), errors.Is(err, jobs.ErrNoJob):
		return ending.As(ending.Usage, ui.Die("%v", err))
	case err != nil:
		return ending.As(ending.Refused, ui.End(ui.Refused(err.Error())))
	case who.Agent == "" && !apply:
		return ui.End(ui.NeedsYou("dry run, nothing stopped", applyLine(strings.TrimSpace("skein job stop "+name)+" --apply")))
	}
	return ui.End(ui.Done(plural(len(lines), "run", "runs") + " stopped"))
}
