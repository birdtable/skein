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
	"time"

	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// SetupBeside is a start's setup run: skein warm --apply, this skein, in
// the worktree, beside the agent's session h on its launcher, which l is or
// routes to. The run is marked under way first, so the agent's brief says
// it runs; a launcher that runs nothing beside a session refuses, and the
// mark is taken back.
func SetupBeside(l spec.Launcher, d paths.Dirs, now func() time.Time) func(ctx context.Context, h spec.Handle, s workspace.Setup) error {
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
		agentDir, err := d.Agent(s.Project, s.Agent)
		if err != nil {
			return err
		}
		record := warmed.RecordFile(agentDir, s.Repo)
		if err := warmed.MarkRunning(record, now()); err != nil {
			return err
		}
		env := map[string]string{"SKEIN_PROJECT": s.Project, "SKEIN_AGENT": s.Agent}
		if err := b.Beside(ctx, h, s.Dir, env, []string{exe, names.Warm, "--apply", "--again"}); err != nil {
			return errors.Join(err, warmed.DoneRunning(record))
		}
		return nil
	}
}
