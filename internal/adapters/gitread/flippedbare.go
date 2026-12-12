package gitread

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// BareWithWorkTree is whether clone has a .git folder of its own, so a
// work tree, and git reads it bare: core.bare=true, which a repo's own
// hook or test that runs git init under a push's inherited GIT_DIR writes
// into the shared config. A fleet clone is never meant to be bare, and git
// answers every read in one with "not the top of its git repository". A
// clone that can't be read, or has no .git folder (a bare mirror is bare
// by its own name, a worktree's .git is a file), is not one.
func BareWithWorkTree(ctx context.Context, clone string) bool {
	if st, err := os.Stat(filepath.Join(clone, ".git")); err != nil || !st.IsDir() {
		return false
	}
	out, err := read(ctx, ShortTimeout(), clone, "rev-parse", "--is-bare-repository")
	return err == nil && strings.TrimSpace(string(out)) == "true"
}
