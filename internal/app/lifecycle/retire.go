package lifecycle

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Remover takes away a worktree of a main clone, never forced: the git
// adapter's WorktreeRemove, which git's own check refuses for a tree with a
// changed or untracked file.
type Remover interface {
	WorktreeRemove(ctx context.Context, main, dir string) error
}

// A Retiring is what `skein remove --apply` does with the folder of an
// agent it takes out of the roster: Remove, a worktree skein added that is
// clean and pushed, or Kept, why it stays. Both empty is no folder there.
// Ignored is what a removal deletes that git ignores there.
type Retiring struct {
	Main, Dir string
	Remove    bool
	Kept      string
	Ignored   []string
}

// RetireWorktree is what w's folder comes to as its agent leaves the roster,
// s the reading of it taken now (R3): removed only where skein added it, a
// worktree of w's main clone under the agents folder that the agent's
// launcher did not make, and only when s says it stood down with nothing
// changed and nothing unpushed. Any other folder is kept, and says why: one
// the roster names itself, one a launcher made, one that is no worktree of
// the main clone, one outside the agents folder or inside the main clone,
// and one with work not saved.
func RetireWorktree(r Reads, l spec.Launcher, w Want, s spec.Settled) Retiring {
	rt := Retiring{Main: w.Main, Dir: w.Dir}
	kept := func(format string, a ...any) Retiring {
		rt.Kept = fmt.Sprintf(format, a...)
		return rt
	}
	switch {
	case w.Repo == "":
		return kept("%s names no repository, so skein added no worktree there", w.Agent)
	case w.Adopted:
		return kept("it is the dir the roster names, which skein did not make")
	}
	if on := OnWhich(l, w.Agent); on.Capabilities().Workspace || on.Capabilities().Remote {
		return kept("the %s launcher made it, and is what clears it", on.Name())
	}
	if why := outside(w); why != "" {
		return kept("it is not a folder skein makes: %s", why)
	}
	found, err := r.Look(w.Main, w.Dir)
	switch {
	case err != nil:
		return kept("it could not be read (%v)", err)
	case found == Missing:
		return Retiring{}
	case found != WorktreeOfMain:
		return kept("it is no worktree of %s, so skein did not add it", w.Main)
	}
	if err := s.Check(); err != nil {
		return kept("%v", err)
	}
	rt.Remove = true
	return rt
}

// RemoveWorktree runs rt's remove through rm, nothing for a folder kept or
// none.
func RemoveWorktree(ctx context.Context, rm Remover, rt Retiring) error {
	if !rt.Remove {
		return nil
	}
	return rm.WorktreeRemove(ctx, rt.Main, rt.Dir)
}
