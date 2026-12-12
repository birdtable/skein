package cmd

// warm, a worktree's setup outputs made again from their inputs: a clone of
// the warm install kept for the inputs' hash, or the step run under its job.

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/warm"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Warm plans, and with --apply makes, the setup outputs of the worktree
// it runs in, as file's roster declares its agent's repo's step.
func Warm(ctx context.Context, d paths.Dirs, file string, again bool) int {
	f, code := load(d, file) //nolint:contextcheck // the roster's load bounds its own registry read, as every command's does
	if code != 0 {
		return code
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	project, agent, _ := jobs.Identity(d, os.Getenv, os.Getwd) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	a, _ := f.Agent(agent)
	step := f.RepoSetup(a.Repo)
	if step == nil {
		return ui.End(ui.Done(fmt.Sprintf("%s declares no setup step for %s's repo", f.Path(), agent)))
	}
	p, err := warm.Here(warm.Seat{Dirs: d, Project: project, Agent: agent, Repo: a.Repo}, cwd, warm.Step(*step), again)
	switch {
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
		return Job(d, JobOptions{Name: job, Argv: argv}), nil //nolint:contextcheck // skein job's run is its own root, with its own signals, as on the command line
	}, time.Now)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	return ui.End(ui.Done(said))
}
