package watch

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// statusGit is a git whose Status answers by folder, and fails for any other.
type statusGit struct {
	spec.Git
	at map[string]spec.Worktree
}

func (g statusGit) Status(_ context.Context, dir string) (spec.Worktree, error) {
	if w, ok := g.at[dir]; ok {
		return w, nil
	}
	return spec.Worktree{}, errors.New("not a worktree")
}
