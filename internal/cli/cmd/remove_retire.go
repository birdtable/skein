package cmd

// What remove does with the worktree of the agent it takes out:
// lifecycle's RetireWorktree over folderReads, and its remove through
// GitWrite, never forced. Only a worktree skein added, read clean and
// pushed once its agent stood down, goes; any other folder stays, and the
// plan says why (R1, R3). What git ignores in it goes with it, so each is
// named first, and a folder whose ignored files can't be read stays (R5).

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// retireWant is tg's agent's folder as a start places it.
func retireWant(tg Target) (lifecycle.Want, error) {
	f, a := tg.Formation, tg.Agent
	home, err := f.HomeDir(tg.Dirs)
	if err != nil {
		return lifecycle.Want{}, err
	}
	w := lifecycle.Want{Project: f.Project, Agent: a.Name, Repo: a.Repo, Branch: a.Branch(), Dir: tg.Dir,
		Agents: filepath.Join(home, "agents"), Adopted: a.Dir != ""}
	if a.Repo != "" {
		if w.Main, err = f.CloneDir(tg.Dirs, a.Repo); err != nil {
			return lifecycle.Want{}, err
		}
	}
	return w, nil
}

// folderNow is tg's folder as read now, the proof a retire takes; stood is
// whether its agent has stood down, or runs no session to stand down.
func folderNow(ctx context.Context, tg Target, stood bool) spec.Settled {
	_, st := lifecycle.Unsaved(ctx, tg.Dir, false, gitRead)
	return spec.Settled{Agent: tg.Agent.Name, Dirty: st.Dirty, Unpushed: st.Unpushed, StoodDown: stood}
}

// cleanAfter is the reading a running agent's stand-down leaves, which the
// plan names before it runs: a stand-down that leaves less refuses the
// remove (R3).
func cleanAfter(agent string) spec.Settled {
	none := 0
	return spec.Settled{Agent: agent, Dirty: &none, Unpushed: &none, StoodDown: true}
}

// retiringOf is what remove does with tg's worktree, by l, the project's
// launchers, and s, the folder's reading.
func retiringOf(ctx context.Context, tg Target, l spec.Launcher, s spec.Settled) lifecycle.Retiring {
	w, err := retireWant(tg)
	if err != nil {
		return lifecycle.Retiring{Dir: tg.Dir, Kept: fmt.Sprintf("where it is could not be read (%v)", err)}
	}
	rt := lifecycle.RetireWorktree(folderReads, l, w, s)
	if !rt.Remove {
		return rt
	}
	if rt.Ignored, err = folderReads.Ignored(ctx, rt.Dir); err != nil {
		rt.Remove, rt.Kept = false, fmt.Sprintf("its ignored files could not be read (%v), so what a remove would delete is not known", err)
	}
	return rt
}

// ignoredNames is ignored as one line, each name escaped for a terminal.
func ignoredNames(ignored []string) string {
	out := make([]string, len(ignored))
	for i, f := range ignored {
		out[i] = ui.Name(f)
	}
	return strings.Join(out, ", ")
}

// planRetireOf says in the plan what remove does with tg's worktree: for a
// running agent, what it does once the stand-down leaves the folder clean
// and pushed; for one that is not, what the folder reads now. l is the
// project's launchers, and lerr why they could not be read.
func planRetireOf(ctx context.Context, tg Target, l spec.Launcher, lerr error, running bool) {
	switch {
	case lerr != nil:
		planRetire(lifecycle.Retiring{Dir: tg.Dir, Kept: fmt.Sprintf("the project's launchers could not be read (%v)", lerr)}, tg.Agent.Name, running)
	case running:
		planRetire(retiringOf(ctx, tg, l, cleanAfter(tg.Agent.Name)), tg.Agent.Name, true)
	default:
		planRetire(retiringOf(ctx, tg, l, folderNow(ctx, tg, true)), tg.Agent.Name, false)
	}
}

// planRetire says rt in the plan: a worktree to remove, once its agent has
// stood down where it runs, or one that stays and why.
func planRetire(rt lifecycle.Retiring, agent string, running bool) {
	switch {
	case rt.Remove && running:
		con.Change("remove the worktree %s  skein added it: once %s has stood down clean and pushed (R3)", ui.Name(rt.Dir), agent)
	case rt.Remove:
		con.Change("remove the worktree %s  skein added it, and it is clean and pushed (R3)", ui.Name(rt.Dir))
	case rt.Kept != "":
		con.Info("the worktree %s stays: %s", ui.Name(rt.Dir), rt.Kept)
	}
	if rt.Remove && len(rt.Ignored) > 0 {
		when := ""
		if running {
			when = ", as it is now"
		}
		con.Change("delete with it what git ignores there%s: %s", when, ignoredNames(rt.Ignored))
	}
}

// retire removes tg's worktree once its agent has stood down, read again
// now, and says what stays and why.
func retire(ctx context.Context, tg Target, l spec.Launcher) {
	rt := retiringOf(ctx, tg, l, folderNow(ctx, tg, true))
	switch {
	case rt.Kept != "":
		con.Info("%s", con.Attn(fmt.Sprintf("the worktree %s stays: %s", ui.Name(rt.Dir), rt.Kept)))
	case !rt.Remove:
	case GitWrite == nil:
		con.Info("%s", con.Attn(fmt.Sprintf("the worktree %s stays: this build removes no worktree", ui.Name(rt.Dir))))
	default:
		// read again since the plan, and said before it goes
		if len(rt.Ignored) > 0 {
			con.Info("deleting with the worktree %s what git ignores there: %s", ui.Name(rt.Dir), ignoredNames(rt.Ignored))
		}
		if err := lifecycle.RemoveWorktree(ctx, GitWrite, rt); err != nil {
			con.Info("%s", con.Attn(fmt.Sprintf("the worktree %s stays: %v", ui.Name(rt.Dir), err)))
		}
	}
}
