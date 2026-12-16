package watch

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// statusGit is a git whose Status answers by folder, and fails for any other.
type statusGit struct {
	spec.Git
	at map[string]spec.Worktree
	// reads counts each Status, where set.
	reads *atomic.Int64
}

func (g statusGit) Status(_ context.Context, dir string) (spec.Worktree, error) {
	if g.reads != nil {
		g.reads.Add(1)
	}
	if w, ok := g.at[dir]; ok {
		return w, nil
	}
	return spec.Worktree{}, errors.New("not a worktree")
}
