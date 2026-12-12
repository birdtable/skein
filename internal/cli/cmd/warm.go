package cmd

// warm, a worktree's setup outputs made again from their inputs: a clone of
// the warm install kept for the inputs' hash, or the step run under its job.

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/warm"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Warm plans, and with --apply makes, the setup outputs of the worktree
// it runs in.
func Warm(ctx context.Context, d paths.Dirs, again bool) int {
	cwd, err := os.Getwd()
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	project, agent, _ := jobs.Identity(d, os.Getenv, os.Getwd) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	p, err := warm.Here(d, project, agent, cwd, again)
	switch {
	case errors.Is(err, warm.ErrNoStep):
		return ui.End(ui.Done(err.Error()))
	case err != nil:
		return ending.As(ending.NotReady, ui.Die("%v", err))
	case p.What == warm.Current:
		return ui.End(ui.Done(p.Line()))
	case con.DryRun():
		con.Info("%s", p.Line())
		return ui.End(ui.NeedsYou("dry run, nothing made", applyLine("skein warm --apply")))
	}
	said, err := warm.Apply(ctx, p, warm.Built(), func(_ context.Context, dir, job string, argv []string) (int, error) {
		if err := os.Chdir(dir); err != nil {
			return 0, err
		}
		return Job(d, JobOptions{Name: job, Argv: argv}), nil
	}, time.Now)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	return ui.End(ui.Done(said))
}
