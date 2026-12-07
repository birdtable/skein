package cmd

// An agent's folder, made ahead of the start that needs it, by skein and
// never as a step handed to a person: the plan names each step (R1),
// the main clone where it is missing and then the folder, and the apply
// makes them: the clone through GitWrite, the folder through the agent's
// launcher where its Caps make one, or GitWrite's worktree add where they
// don't.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
)

// GitWrite adds the git worktree of an agent whose launcher makes no folder of its own: the git
// adapter, which cmd/skein wires. nil adds none, and a step that needs one fails saying so.
var GitWrite workspace.GitWrite

// folderReads is what deciding a folder reads: gitread's, or a test's.
var folderReads lifecycle.Reads = clones{}

// clones is lifecycle.Reads over gitread.
type clones struct{}

// Look is gitread.Look in lifecycle's words.
func (clones) Look(main, dir string) (lifecycle.Found, error) {
	f, err := gitread.Look(main, dir)
	return map[gitread.Found]lifecycle.Found{gitread.Missing: lifecycle.Missing, gitread.File: lifecycle.File, gitread.Folder: lifecycle.Folder,
		gitread.Clone: lifecycle.Clone, gitread.WorktreeOfMain: lifecycle.WorktreeOfMain, gitread.WorktreeElse: lifecycle.WorktreeElse}[f], err
}

// FetchIfOld is gitread.FetchIfOld.
func (clones) FetchIfOld(ctx context.Context, main string, age time.Duration, now time.Time) (time.Time, error) {
	return gitread.FetchIfOld(ctx, main, age, now)
}

// Branch is gitread.Branch.
func (clones) Branch(ctx context.Context, main, name string) (string, string, error) {
	return gitread.Branch(ctx, main, name)
}

// Default is gitread.Default as a Ref.
func (clones) Default(ctx context.Context, main string) (workspace.Ref, error) {
	name, at, err := gitread.Default(ctx, main)
	return workspace.Ref{Name: name, Commit: at}, err
}

// Worktrees is gitread.Worktrees in lifecycle's words.
func (clones) Worktrees(ctx context.Context, main string) ([]lifecycle.Worktree, error) {
	wts, err := gitread.Worktrees(ctx, main)
	out := make([]lifecycle.Worktree, 0, len(wts))
	for _, w := range wts {
		out = append(out, lifecycle.Worktree{Dir: w.Dir, Branch: w.Branch})
	}
	return out, err
}

// Included is gitread.Included.
func (clones) Included(ctx context.Context, main string) ([]string, error) {
	return gitread.Included(ctx, main)
}

// Absent is gitread.Absent.
func (clones) Absent(dir string, files []string) []string { return gitread.Absent(dir, files) }

// branchOf is the branch a's folder is made on: formation's Branch.
func branchOf(a formation.Agent) string { return a.Branch() }

// cloneURL is where a roster's repo, owner/name, is cloned from.
func cloneURL(repo string) string { return "https://github.com/" + repo }

// folders puts ahead of each start in p the steps that make what it needs:
// each main clone missing, the first time a start needs it, then the
// worktree that is its folder; or blocks the start whose folder skein may
// not make or use, or whose clone the machine's git login does not reach
// Only a start the guards admitted is asked, so a queue's
// agents get their folders as they are admitted. An instance's folder is
// its kind's, and is not decided here.
func folders(ctx context.Context, fl *crew, p *plan.Plan) {
	home, err := fl.Roster.HomeDir(fl.Dirs)
	if err != nil {
		return
	}
	out := make([]plan.Action, 0, len(p.Actions))
	cloning := map[string]bool{}
	clone := func(act plan.Action, c *workspace.Clone) {
		if c != nil && !cloning[c.Dir] {
			cloning[c.Dir] = true
			out = append(out, plan.Action{Do: plan.Clone, Agent: act.Agent, Kind: act.Kind, Reason: lifecycle.CloneLine(*c, home), Clone: c})
		}
	}
	logins := doctor.NewReach(readAccess)
	for _, act := range p.Actions {
		if act.Starts() && lifecycle.Remote(fl.Launcher, act.Agent) {
			out = append(out, fl.remoteFolder(act)...)
			continue
		}
		n := fl.folder(ctx, act, filepath.Join(home, "agents"))
		cs, finding := fl.addDirClones(act, home), ""
		if n.Clone != nil {
			cs = append([]*workspace.Clone{n.Clone}, cs...)
		}
		if n.Blocked == "" {
			n.Blocked, finding = logins.Blocked(ctx, n.Denied, cs)
		}
		if n.Blocked != "" {
			act.Do, act.Reason, act.Code, act.Dispatch, act.Finding = plan.Blocked, n.Blocked, ending.Code(ending.NotReady), false, finding
			out = append(out, act)
			continue
		}
		for _, c := range cs {
			clone(act, c)
		}
		if n.Make != nil {
			out = append(out, plan.Action{Do: plan.Worktree, Agent: act.Agent, Kind: act.Kind, Reason: lifecycle.Line(*n.Make), Workspace: n.Make})
		}
		if n.Include != nil {
			out = append(out, plan.Action{Do: plan.Include, Agent: act.Agent, Kind: act.Kind, Reason: lifecycle.IncludeLine(*n.Include), Include: n.Include})
		}
		if n.Unread != "" {
			p.Warnings = append(p.Warnings, n.Unread)
		}
		out = append(out, act)
	}
	p.Actions = fl.arms(ctx, out, p)
}

// remoteFolder is the steps ahead of a start on a launcher that makes the
// folder on its own machine: no clone and no worktree here, and the
// folder is not read. The workspace it names is provided, so the start that
// follows has it.
func (fl *crew) remoteFolder(act plan.Action) []plan.Action {
	ag, ok := fl.Roster.Agent(act.Agent)
	if !ok {
		return []plan.Action{act}
	}
	on := lifecycle.OnWhich(fl.Launcher, act.Agent)
	w := workspace.Workspace{Project: fl.Roster.Project, Agent: ag.Name, Repo: ag.Repo, Branch: branchOf(ag)}
	reason := fmt.Sprintf("%s makes %s's folder from %s on %s when it starts", on.Name(), ag.Name, ag.Repo, w.Branch)
	return []plan.Action{{Do: plan.Worktree, Agent: act.Agent, Kind: act.Kind, Reason: reason, Workspace: &w}, act}
}

// addDirClones are the clones a start's add_dirs folders need: each folder
// that is <home>/repos/<owner>/<name> and is not there.
func (fl *crew) addDirClones(act plan.Action, home string) []*workspace.Clone {
	if !act.Starts() {
		return nil
	}
	var out []*workspace.Clone
	for _, a := range fl.Agents {
		if a.Name != act.Agent {
			continue
		}
		for _, d := range a.Effective.AddDirs {
			p, err := fl.Roster.AddDir(fl.Dirs, d)
			repo := cloneOf(home, p)
			if err != nil || repo == "" {
				continue
			}
			if c, err := lifecycle.CloneNeed(folderReads, repo, cloneURL(repo), p); err == nil && c != nil {
				out = append(out, c)
			}
		}
	}
	return out
}

// folder is what act's agent's folder needs, nothing for an action that is
// not a start.
func (fl *crew) folder(ctx context.Context, act plan.Action, agents string) lifecycle.Need {
	ag, ok := fl.Roster.Agent(act.Agent)
	if !act.Starts() || !ok {
		return lifecycle.Need{}
	}
	w := lifecycle.Want{Project: fl.Roster.Project, Agent: ag.Name, Repo: ag.Repo, Branch: branchOf(ag), Agents: agents, Adopted: ag.Dir != "", URL: cloneURL(ag.Repo)}
	var err error
	if w.Dir, err = fl.Roster.AgentDir(fl.Dirs, ag); err != nil {
		return lifecycle.Need{}
	}
	if ag.Repo != "" {
		if w.Main, err = fl.Roster.CloneDir(fl.Dirs, ag.Repo); err != nil {
			return lifecycle.Need{}
		}
	}
	return lifecycle.Decide(ctx, folderReads, w, fl.Now())
}

// provide makes w: by the agent's launcher where its Caps make the folder,
// else as a git worktree. A w planned before its clone was there is
// decided again now that it is.
func (fl *crew) provide(ctx context.Context, w workspace.Workspace) error {
	if w.Base.Name == "" && !lifecycle.Remote(fl.Launcher, w.Agent) {
		n := lifecycle.Decide(ctx, folderReads, lifecycle.Want{Project: w.Project, Agent: w.Agent, Repo: w.Repo, Main: w.Main, Dir: w.Dir,
			Branch: w.Branch, Agents: filepath.Dir(w.Dir)}, fl.Now())
		switch {
		case n.Blocked != "":
			return errors.New(n.Blocked)
		case n.Make == nil:
			return nil
		}
		w = *n.Make
	}
	if _, err := lifecycle.Provide(ctx, fl.Launcher, w); !errors.Is(err, spec.ErrNotSupported) {
		return err
	}
	if GitWrite == nil {
		return errors.New("this build adds no git worktree")
	}
	return GitWrite.WorktreeAdd(ctx, w.Main, w.Dir, w.Branch, w.Base, w.New)
}

// include copies in's files, read now where the plan was made before the
// clone was there to read.
func include(ctx context.Context, in workspace.Include) ([]string, error) {
	if GitWrite == nil {
		return nil, errors.New("this build copies no ignored files")
	}
	if in.Files == nil {
		files, err := folderReads.Included(ctx, in.Main)
		if err != nil {
			return nil, err
		}
		in.Files = folderReads.Absent(in.Dir, files)
	}
	return GitWrite.Include(ctx, in.Main, in.Dir, in.Files)
}

// cloneRepo makes c, a main clone, through GitWrite.
func cloneRepo(ctx context.Context, c workspace.Clone) error {
	if GitWrite == nil {
		return errors.New("this build clones nothing")
	}
	return GitWrite.Clone(ctx, c.URL, c.Dir)
}
