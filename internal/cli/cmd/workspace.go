package cmd

// What making an agent's folder is handed (loop's ports): lifecycle's
// decisions and doctor's login findings, over gitread's reads of a main
// clone, and the git write cmd/skein wires.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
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

// Ignored is gitread.Ignored.
func (clones) Ignored(ctx context.Context, dir string) ([]string, error) {
	return gitread.Ignored(ctx, dir)
}

// Absent is gitread.Absent.
func (clones) Absent(dir string, files []string) []string { return gitread.Absent(dir, files) }

// branchOf is the branch a's folder is made on: the agent's Branch.
func branchOf(a roster.Agent) string { return a.Branch() }

// folderHost is loop's folder ports for fl.
type folderHost struct{ fl *crew }

// withHost hands fl its ports, and the turns its rounds would put (begunTurns).
func withHost(fl *crew) *crew {
	h := folderHost{fl}
	fl.Host, fl.Words, fl.Logins = h, h, h
	fl.turns = newBegunTurns(fl.Dirs.State, fl.Roster.Project)
	fl.DownWork = fl.downWork
	return fl
}

// Remote is lifecycle's, of the launcher agent runs on.
func (h folderHost) Remote(agent string) (string, bool) {
	return lifecycle.OnWhich(h.fl.Launcher, agent).Name(), lifecycle.Remote(h.fl.Launcher, agent)
}

// Decide is lifecycle.Decide over folderReads.
func (folderHost) Decide(ctx context.Context, w loop.Want, now time.Time) loop.Need {
	return loop.Need(lifecycle.Decide(ctx, folderReads, lifecycle.Want(w), now))
}

// CloneNeed is lifecycle.CloneNeed over folderReads.
func (folderHost) CloneNeed(repo, url, dir string) (*workspace.Clone, error) {
	return lifecycle.CloneNeed(folderReads, repo, url, dir)
}

// Provide is lifecycle.Provide by fl's launcher.
func (h folderHost) Provide(ctx context.Context, w workspace.Workspace) error {
	_, err := lifecycle.Provide(ctx, h.fl.Launcher, w)
	return err
}

// Included is folderReads'.
func (folderHost) Included(ctx context.Context, main string) ([]string, error) {
	return folderReads.Included(ctx, main)
}

// Absent is folderReads'.
func (folderHost) Absent(dir string, files []string) []string { return folderReads.Absent(dir, files) }

// ArmStep is lifecycle.ArmStep, nothing where no reads are wired.
func (folderHost) ArmStep(ctx context.Context, repo, main, hooks string) (*workspace.Arm, string) {
	reads, armer := spec.Wired.Arming()
	if reads == nil {
		return nil, ""
	}
	return lifecycle.ArmStep(ctx, reads, armer, repo, main, hooks)
}

// CloneLine is lifecycle.CloneLine.
func (folderHost) CloneLine(c workspace.Clone, home string) string {
	return lifecycle.CloneLine(c, home)
}

// WorktreeLine is lifecycle.Line.
func (folderHost) WorktreeLine(w workspace.Workspace) string { return lifecycle.Line(w) }

// IncludeLine is lifecycle.IncludeLine.
func (folderHost) IncludeLine(in workspace.Include) string { return lifecycle.IncludeLine(in) }

// ArmLine is lifecycle.ArmLine.
func (folderHost) ArmLine(a workspace.Arm) string { return lifecycle.ArmLine(a) }

// Reach is doctor's, over readAccess.
func (folderHost) Reach() loop.Reach { return doctor.NewReach(readAccess) }

// SignIn is doctor's line for a home, over ReadLogin.
func (folderHost) SignIn() func(spec.Home) (string, string) {
	lines := doctor.NewLines(ReadLogin)
	return func(h spec.Home) (string, string) {
		return lines.Of(logins.Home{Label: h.Label, Dir: h.Dir, Default: h.Default})
	}
}
