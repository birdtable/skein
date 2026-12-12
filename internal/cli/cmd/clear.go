package cmd

// clear: an agent removes paths of its own, in its scratch or among its
// worktree's untracked and ignored files, where rm -rf with a glob or a
// variable would stop at Claude Code's safety prompt for a person. A dry
// run until --apply (R1), naming each path, what it holds and its root. A
// path outside them refuses the whole call, removes nothing, and is
// recorded for the agent's lead to be told.

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/removal"
	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ClearOptions are clear's arguments: the roster's file and the paths.
type ClearOptions struct {
	File  string
	Paths []string
}

// clearWeighMax is how many entries a path's weighing walks before it says
// "at least".
const clearWeighMax = 200_000

// Clear plans the removal of o.Paths, and with --apply removes them.
func Clear(o ClearOptions) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	project, agent, _ := jobs.Identity(d, os.Getenv, os.Getwd) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	if project == "" || agent == "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("skein clear removes an agent's own files, and this is not an agent's session: use rm")))
	}
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	cwd, err := os.Getwd() //nolint:forbidigo // a relative path is the caller's, read from where it stands
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the folder you are in: %v", err))
	}
	deps := clearDeps(d, t.Formation.Project, t.Formation.Home, agent, cwd)
	if a, ok := t.Formation.Agent(agent); ok {
		if dir, err := t.Formation.AgentDir(d, a); err == nil {
			deps.Worktree = dir
		}
	}
	ctx := context.Background()
	p, err := removal.PlanFor(ctx, deps, o.Paths)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%v: skein %s <path>... --apply", err, names.Clear))
	}
	if len(p.Refused) > 0 {
		return refuseClear(ctx, d, project, agent, p)
	}
	n := planClear(p)
	if n == 0 {
		return ui.End(ui.Done("nothing to remove"))
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing removed", applyLine(names.Expand(names.Tool+" {clear} "+strings.Join(o.Paths, " ")+" --apply"))))
	}
	return applyClear(d, project, agent, p)
}

// clearDeps are the plan's reads: the agent's scratch, and its worktree
// as the default layout has it until the roster says where.
func clearDeps(d paths.Dirs, project, home, agent, cwd string) removal.Deps {
	deps := removal.Deps{Cwd: cwd, Real: agentdir.Real, Tracked: gitread.Tracked,
		Kind: func(p string) (removal.Kind, error) {
			there, link, err := agentdir.Look(p)
			switch {
			case err != nil || !there:
				return removal.Missing, err
			case link:
				return removal.Link, nil
			}
			return removal.Present, nil
		},
		Weigh: func(p string) (int64, int, error) {
			s, err := agentdir.Size(p, clearWeighMax)
			return s.Bytes, s.Entries, err
		}}
	if s, err := d.Scratch(project, agent); err == nil {
		deps.Scratch = s
	}
	if w, err := d.AgentDir(project, home, agent, ""); err == nil {
		deps.Worktree = w
	}
	return deps
}

// planClear says each path that goes, and is how many are there.
func planClear(p removal.Plan) int {
	n := 0
	for _, it := range p.Items {
		if it.Gone {
			con.Info("not there %s", ui.Name(it.Arg))
			continue
		}
		n++
		con.Change("remove %s  %s, %s, in the agent's %s", ui.Name(it.Path), sizeOf(it.Bytes), plural(it.Files, "file", "files"), it.Root)
	}
	return n
}

// refuseClear says why each refused path may not go, records the refusal
// for the agent's lead (a ledger line, and a guard.decision line the watch
// tells the lead from), and ends refused. A dry run records nothing.
func refuseClear(ctx context.Context, d paths.Dirs, project, agent string, p removal.Plan) int {
	for _, r := range p.Refused {
		con.Info("%s", con.Attn("refused "+r.Error()))
	}
	if !con.DryRun() {
		_ = ledger.Append(d, ledger.Line{At: fleetNow(), Project: project, Agent: agent, Action: ledger.ClearRefused, Reason: p.Why(), By: caller()}) //nolint:errcheck,contextcheck // the refusal stands whether or not its line is kept; ledger.Append is the surface's baselined call
		_ = event.Send(ctx, engineEvents(d.State), d, removal.RefusedEvent(project, agent, p, fleetNow()))                                            //nolint:errcheck // the refusal stands; a lost line costs the lead's note
	}
	return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("nothing removed: %s refused", plural(len(p.Refused), "path", "paths")))))
}

// applyClear removes what the plan says goes, writes its ledger line, and
// says what was freed and what could not be removed.
func applyClear(d paths.Dirs, project, agent string, p removal.Plan) int {
	var freed int64
	var gone []string
	for _, it := range p.Items {
		if !it.Gone {
			freed += it.Bytes
			gone = append(gone, it.Path)
		}
	}
	errs := removal.Apply(p, agentdir.Remove)
	reason := fmt.Sprintf("%s, %s: %s", plural(len(gone), "path", "paths"), sizeOf(freed), strings.Join(gone, " "))
	for _, err := range errs {
		reason += "; not removed: " + err.Error()
	}
	_ = ledger.Append(d, ledger.Line{At: fleetNow(), Project: project, Agent: agent, Action: ledger.Cleared, Reason: reason, By: caller()}) //nolint:errcheck,contextcheck // the files are gone either way; ledger.Append is the surface's baselined call
	if len(errs) > 0 {
		for _, err := range errs {
			con.Info("%s", con.Attn("not removed: "+err.Error()))
		}
		return ending.As(ending.Failed, ui.End(ui.Failed(fmt.Sprintf("%s could not be removed", plural(len(errs), "path", "paths")))))
	}
	return ui.End(ui.Done("removed, " + sizeOf(freed) + " freed"))
}
