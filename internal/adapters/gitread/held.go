package gitread

// A repository that holds commits no remote has is kept by every prune, and
// test runs leave them by the thousand, so that answer is kept (kept.go) and
// git is not asked again until the repository moves. No other answer is
// kept: a kept one may only keep a folder, never have it deleted.

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/spec"
)

//nolint:gochecknoglobals // the process's own reads, as kept.go's
var holds fingerprint.Kept[string, spec.Worktree]

// errNotHeld is a read that found no commit to hold dir for, so it is not kept.
var errNotHeld = errors.New("no commit held")

// HeldStatus is spec.HeldReader's: Status, but a tree with nothing to commit
// and commits no remote holds is read once, until its git files or a
// remote's refs move.
func (DefaultBranch) HeldStatus(ctx context.Context, dir string) (spec.Worktree, error) {
	st, err := keptIn(&holds, "held", dir, dir, remoteRefDirs(dir), func() (spec.Worktree, error) {
		st, err := Read(ctx, dir)
		if err == nil && (st.Dirty == nil || *st.Dirty > 0 || st.Unpushed == nil || *st.Unpushed == 0) {
			err = errNotHeld
		}
		return st, err
	})
	if errors.Is(err, errNotHeld) {
		return st, nil
	}
	return st, err
}

// remoteRefDirs are the folders under dir's refs/remotes: a push or a fetch
// of any remote's branch renames a file into one of them.
func remoteRefDirs(dir string) []string {
	_, common := gitDirs(dir)
	root := filepath.Join(common, "refs", "remotes")
	out := []string{root}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error { //nolint:errcheck // a folder not walked is stat'd by its parent
		if err == nil && d.IsDir() && path != root {
			out = append(out, path)
		}
		return nil
	})
	return out
}
