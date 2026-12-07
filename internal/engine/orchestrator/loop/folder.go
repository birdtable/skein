package loop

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
	"strings"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
)

// CloneURL is where a roster's repo, owner/name, is cloned from.
func CloneURL(repo string) string { return "https://github.com/" + repo }

// CloneOf is owner/name when p is <home>/repos/<owner>/<name>, the main
// clone setup makes for a repo, or "".
func CloneOf(home, p string) string {
	rel, err := filepath.Rel(home, p)
	if err != nil {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 3 || parts[0] != "repos" || parts[1] == ".." || parts[1] == "." {
		return ""
	}
	return parts[1] + "/" + parts[2]
}

// Folders puts ahead of each start in p the steps that make what it needs:
// each main clone missing, the first time a start needs it, then the
// worktree that is its folder; or blocks the start whose folder skein may
// not make or use, or whose clone the machine's git login does not reach
// Only a start the guards admitted is asked, so a queue's
// agents get their folders as they are admitted. An instance's folder is
// its kind's, and is not decided here.
func (c *Crew) Folders(ctx context.Context, p *plan.Plan) {
	home, err := c.Roster.HomeDir(c.Dirs)
	if err != nil {
		return
	}
	out := make([]plan.Action, 0, len(p.Actions))
	cloning := map[string]bool{}
	clone := func(act plan.Action, cl *workspace.Clone) {
		if cl != nil && !cloning[cl.Dir] {
			cloning[cl.Dir] = true
			out = append(out, plan.Action{Do: plan.Clone, Agent: act.Agent, Kind: act.Kind, Reason: lifecycle.CloneLine(*cl, home), Clone: cl})
		}
	}
	logins := doctor.NewReach(c.ReadRepo)
	for _, act := range p.Actions {
		if act.Starts() && lifecycle.Remote(c.Launcher, act.Agent) {
			out = append(out, c.remoteFolder(act)...)
			continue
		}
		n := c.folder(ctx, act, filepath.Join(home, "agents"))
		cs, finding := c.addDirClones(act, home), ""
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
		for _, cl := range cs {
			clone(act, cl)
		}
		out = append(out, folderSteps(act, n)...)
		if n.Unread != "" {
			p.Warnings = append(p.Warnings, n.Unread)
		}
		out = append(out, act)
	}
	p.Actions = c.arms(ctx, out, p)
}

// folderSteps is the worktree n adds ahead of act and the ignored files
// copied into it, either or neither.
func folderSteps(act plan.Action, n lifecycle.Need) []plan.Action {
	var out []plan.Action
	if n.Make != nil {
		out = append(out, plan.Action{Do: plan.Worktree, Agent: act.Agent, Kind: act.Kind, Reason: lifecycle.Line(*n.Make), Workspace: n.Make})
	}
	if n.Include != nil {
		out = append(out, plan.Action{Do: plan.Include, Agent: act.Agent, Kind: act.Kind, Reason: lifecycle.IncludeLine(*n.Include), Include: n.Include})
	}
	return out
}

// remoteFolder is the steps ahead of a start on a launcher that makes the
// folder on its own machine: no clone and no worktree here, and the
// folder is not read. The workspace it names is provided, so the start that
// follows has it.
func (c *Crew) remoteFolder(act plan.Action) []plan.Action {
	ag, ok := c.Roster.Agent(act.Agent)
	if !ok {
		return []plan.Action{act}
	}
	on := lifecycle.OnWhich(c.Launcher, act.Agent)
	w := workspace.Workspace{Project: c.Roster.Project, Agent: ag.Name, Repo: ag.Repo, Branch: ag.Branch()}
	reason := fmt.Sprintf("%s makes %s's folder from %s on %s when it starts", on.Name(), ag.Name, ag.Repo, w.Branch)
	return []plan.Action{{Do: plan.Worktree, Agent: act.Agent, Kind: act.Kind, Reason: reason, Workspace: &w}, act}
}

// addDirClones are the clones a start's add_dirs folders need: each folder
// that is <home>/repos/<owner>/<name> and is not there.
func (c *Crew) addDirClones(act plan.Action, home string) []*workspace.Clone {
	if !act.Starts() {
		return nil
	}
	var out []*workspace.Clone
	for _, a := range c.Agents {
		if a.Name != act.Agent {
			continue
		}
		for _, d := range a.Effective.AddDirs {
			p, err := c.Roster.AddDir(c.Dirs, d)
			repo := CloneOf(home, p)
			if err != nil || repo == "" {
				continue
			}
			if cl, err := lifecycle.CloneNeed(c.FolderReads, repo, CloneURL(repo), p); err == nil && cl != nil {
				out = append(out, cl)
			}
		}
	}
	return out
}

// folder is what act's agent's folder needs, nothing for an action that is
// not a start.
func (c *Crew) folder(ctx context.Context, act plan.Action, agents string) lifecycle.Need {
	ag, ok := c.Roster.Agent(act.Agent)
	if !act.Starts() || !ok {
		return lifecycle.Need{}
	}
	w := lifecycle.Want{Project: c.Roster.Project, Agent: ag.Name, Repo: ag.Repo, Branch: ag.Branch(), Agents: agents, Adopted: ag.Dir != "", URL: CloneURL(ag.Repo)}
	var err error
	if w.Dir, err = c.Roster.AgentDir(c.Dirs, ag); err != nil {
		return lifecycle.Need{}
	}
	if ag.Repo != "" {
		if w.Main, err = c.Roster.CloneDir(c.Dirs, ag.Repo); err != nil {
			return lifecycle.Need{}
		}
	}
	return lifecycle.Decide(ctx, c.FolderReads, w, c.Now())
}

// Provide makes w: by the agent's launcher where its Caps make the folder,
// else as a git worktree. A w planned before its clone was there is
// decided again now that it is.
func (c *Crew) Provide(ctx context.Context, w workspace.Workspace) error {
	if w.Base.Name == "" && !lifecycle.Remote(c.Launcher, w.Agent) {
		n := lifecycle.Decide(ctx, c.FolderReads, lifecycle.Want{Project: w.Project, Agent: w.Agent, Repo: w.Repo, Main: w.Main, Dir: w.Dir,
			Branch: w.Branch, Agents: filepath.Dir(w.Dir)}, c.Now())
		switch {
		case n.Blocked != "":
			return errors.New(n.Blocked)
		case n.Make == nil:
			return nil
		}
		w = *n.Make
	}
	if _, err := lifecycle.Provide(ctx, c.Launcher, w); !errors.Is(err, spec.ErrNotSupported) {
		return err
	}
	if c.GitWrite == nil {
		return errors.New("this build adds no git worktree")
	}
	return c.GitWrite.WorktreeAdd(ctx, w.Main, w.Dir, w.Branch, w.Base, w.New)
}

// Include copies in's files, read now where the plan was made before the
// clone was there to read.
func (c *Crew) Include(ctx context.Context, in workspace.Include) ([]string, error) {
	if c.GitWrite == nil {
		return nil, errors.New("this build copies no ignored files")
	}
	if in.Files == nil {
		files, err := c.FolderReads.Included(ctx, in.Main)
		if err != nil {
			return nil, err
		}
		in.Files = c.FolderReads.Absent(in.Dir, files)
	}
	return c.GitWrite.Include(ctx, in.Main, in.Dir, in.Files)
}

// CloneRepo makes cl, a main clone, through GitWrite.
func (c *Crew) CloneRepo(ctx context.Context, cl workspace.Clone) error {
	if c.GitWrite == nil {
		return errors.New("this build clones nothing")
	}
	return c.GitWrite.Clone(ctx, cl.URL, cl.Dir)
}
