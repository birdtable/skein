package lifecycle

// A repo's setup step at the start that makes an agent's worktree: the
// plan names it on the start (R1, loop's setupAt), and the start runs it
// beside the agent's session, as skein warm --apply in the worktree, so
// the session never waits on a job's slot or the step.

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// SetupBeside is a start's setup run: skein warm --apply, this skein, in
// the worktree, beside the agent's session h on its launcher, which l is or
// routes to. The run is marked under way first, through mark, which hands
// back the mark's undo, so the agent's brief says it runs; a launcher that
// runs nothing beside a session refuses, and a Beside that fails takes the
// mark back.
func SetupBeside(l spec.Launcher, mark func(workspace.Setup) (undo func() error, err error)) func(ctx context.Context, h spec.Handle, s workspace.Setup) error {
	return func(ctx context.Context, h spec.Handle, s workspace.Setup) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		on := l
		if r, ok := spec.RoleOf[spec.Router](l); ok {
			one, err := r.For(s.Agent)
			if err != nil {
				return err
			}
			on = one
		}
		b, ok := spec.RoleOf[spec.Besider](on)
		if !ok {
			return fmt.Errorf("%s runs nothing beside a session: run skein %s --apply in %s", on.Name(), names.Warm, s.Dir)
		}
		return step.Act(ctx, func(ctx context.Context) error { // the run and the mark that says it is under way
			undo, err := mark(s)
			if err != nil {
				return err
			}
			env := map[string]string{"SKEIN_PROJECT": s.Project, "SKEIN_AGENT": s.Agent}
			if err := b.Beside(ctx, h, s.Dir, env, []string{exe, names.Warm, "--apply", "--again"}); err != nil {
				return errors.Join(err, undo())
			}
			return nil
		})
	}
}

// SetupGuard is the start's setup check (R4, last), for the guards'
// registry: an agent of f whose worktree's last run of its repo's setup step
// failed, as failed reads it, is held until a person runs skein warm --apply
// and it ends 0.
func SetupGuard(f *formation.Formation, failed func(project, agent, repo string, run []string) (string, error)) (string, contract.Guard) {
	return guard.NameSetup, guard.Setup{Failed: func(project, agent string) (string, error) {
		a, ok := f.Agent(agent)
		if !ok || a.Repo == "" {
			return "", nil
		}
		step := f.RepoSetup(a.Repo)
		if step == nil {
			return "", nil
		}
		return failed(project, agent, a.Repo, step.Run)
	}}
}
