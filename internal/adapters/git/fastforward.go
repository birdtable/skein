package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/kernel/workspace"
)

// FastForward moves clone's checkout of branch to origin's, as git merge
// --ff-only does and nothing more: no merge commit, nothing of the clone's
// own changed, an ignored file neither (operator, 29 Oct, option A, #657). The caller has read the
// clone behind with nothing in the way, and its config free of programs a checkout would
// run, just before (gitread.LagOf, and gitread.RefuseCheckoutConfig over
// gitrun.Programs; a worktree add asks the same through Writer.Refuse),
// and only the roster's clone is given. It never runs while another git
// holds lock, the clone's index.lock: it tries once, and a lock that is
// there, or that a merge meets, is workspace.ErrLocked, left as it is for
// a later round to try again. It never removes the lock, and never waits
// for it, so a round holds its lock no longer (#663's review).
func (w Writer) FastForward(ctx context.Context, clone, branch, lock string) error {
	argv, err := FastForwardArgv(clone, branch)
	if err != nil {
		return err
	}
	run := w.Run
	if run == nil {
		run = func(ctx context.Context, _ []string) ([]byte, error) { return nil, fastForward(ctx, clone, branch) }
	}
	if lockHeld(lock) {
		return fmt.Errorf("another git holds %s: %w", lock, workspace.ErrLocked)
	}
	if _, err := run(ctx, argv); err != nil {
		if strings.Contains(err.Error(), "index.lock") {
			return fmt.Errorf("another git holds %s: %w", lock, workspace.ErrLocked)
		}
		return err
	}
	return nil
}

// lockHeld is whether lock is there. One that can't be read is held: the
// safe side, as a git that can't tell takes the lock to be another's.
func lockHeld(lock string) bool {
	_, err := os.Stat(lock)
	return !errors.Is(err, os.ErrNotExist)
}

// FastForwardArgv is the git command line that fast-forwards clone's
// checkout to origin's branch.
func FastForwardArgv(clone, branch string) ([]string, error) {
	switch {
	case clone == "" || strings.HasPrefix(clone, "-"):
		return nil, fmt.Errorf("%q is not a clone's folder", clone)
	case branch == "" || strings.HasPrefix(branch, "-") || strings.Contains(branch, "..") || strings.ContainsAny(branch, " \t\n~^:?*[\\"):
		return nil, fmt.Errorf("%q is not a branch name", branch)
	}
	return append(start(), "-C", clone, "merge", "--ff-only", "--no-overwrite-ignore", "--quiet", "refs/remotes/origin/"+branch), nil
}
