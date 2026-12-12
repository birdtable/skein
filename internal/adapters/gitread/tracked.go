package gitread

// Whether git tracks a path of a worktree, for skein clear, which removes
// only what git does not: read-only, git ls-files over the index.

import (
	"context"

	"github.com/birdtable/go-gitrun/gitrun"
)

// Tracked is whether git's index in dir holds rel, or a file under it:
// committed or staged. rel is read as a name, never a pattern.
func Tracked(ctx context.Context, dir, rel string) (bool, error) {
	lit := literal()
	val, err := lit.Value(rel)
	if err != nil {
		return false, err
	}
	out, err := git(ctx, ShortTimeout(), dir, verb("ls-files", append(words("ls-files", "-z", "--"), gitrun.Slot(lit))...), val)
	if err != nil {
		return false, err
	}
	return len(out) > 0, nil
}
