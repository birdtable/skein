package cmd

// What making an agent's folder is handed (loop.Crew's Folders): the git
// write cmd/skein wires, and gitread's reads of a main clone.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/formation"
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

// Absent is gitread.Absent.
func (clones) Absent(dir string, files []string) []string { return gitread.Absent(dir, files) }

// branchOf is the branch a's folder is made on: formation's Branch.
func branchOf(a formation.Agent) string { return a.Branch() }
