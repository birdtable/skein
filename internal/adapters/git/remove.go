package git

import (
	"context"
	"errors"
	"strings"

	"github.com/birdtable/go-gitrun/gitrun"
)

// WorktreeRemove takes away dir, a worktree of main, as git worktree remove
// does, never forced: git's own check refuses a tree with a changed or
// untracked file, a locked tree, the main clone and a folder that is no
// worktree, and leaves it on disk (gitrun, v0.3.11). Whether dir is skein's
// to remove, and settled, is lifecycle's; this package decides nothing.
func (w Writer) WorktreeRemove(ctx context.Context, main, dir string) error {
	argv, err := RemoveArgv(main, dir)
	if err != nil {
		return err
	}
	if w.Run == nil {
		return worktreeRemove(ctx, main, dir)
	}
	_, err = w.Run(ctx, argv)
	return err
}

// RemoveArgv is the git command line that removes dir from main's
// worktrees: never with --force.
func RemoveArgv(main, dir string) ([]string, error) {
	if main == "" || dir == "" {
		return nil, errors.New("a worktree's remove needs its main clone and its folder")
	}
	for _, v := range []string{main, dir} {
		if strings.HasPrefix(v, "-") {
			return nil, errors.New(v + " is not a folder git is given")
		}
	}
	return append(hooksOff(), "-C", main, "worktree", "remove", "--", dir), nil
}

// worktreeRemove runs git worktree remove of dir in main, the one form
// gitrun takes for it.
func worktreeRemove(ctx context.Context, main, dir string) error {
	m, err := path(main)
	if err != nil {
		return err
	}
	d, err := path(dir)
	if err != nil {
		return err
	}
	// NoAccount, as worktreeAdd's: a remove needs nothing of the account's
	// config
	v := gitrun.Verb{Name: "worktree-remove", Args: append(words("worktree", "remove", "--"), gitrun.Slot(gitrun.Path())), NoAccount: true}
	return write(ctx, "worktree remove", m.String(), v, nil, d)
}
