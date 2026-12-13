package gitread

import (
	"context"
	"fmt"
)

// CleanTree is the tree of HEAD in the worktree at dir, where nothing in it is
// changed, staged or untracked: the tree a run there runs on, for skein job's
// proof of a tier. A worktree that is not clean is "" and no error, naming its
// first dirty path in why; one that could not be read is the error, never a
// tree (R5).
func CleanTree(ctx context.Context, dir string) (tree, why string, err error) {
	st, err := statusOnce(ctx, dir, min(StatusTimeout(), MaxStatusTimeout))
	if err != nil {
		return "", "", err
	}
	if st.Dirty == nil {
		return "", "", fmt.Errorf("git status of %s was not read", dir)
	}
	if n := *st.Dirty; n > 0 {
		why := fmt.Sprintf("%d paths are changed or untracked", n)
		if len(st.Paths) > 0 {
			why += ", " + st.Paths[0] + " among them"
		}
		return "", why, nil
	}
	cs, err := Recent(ctx, dir, "HEAD", 1)
	if err != nil {
		return "", "", err
	}
	return cs[0].Tree, "", nil
}
