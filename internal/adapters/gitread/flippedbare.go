package gitread

import (
	"context"
	"fmt"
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

// BareLine is BareWithWorkTree's finding, as one line: the clone, what
// wrote it and the command that repairs it.
func BareLine(clone string) string {
	return fmt.Sprintf("clone %s has core.bare=true but a work tree, which a hook or test running git init under the push's GIT_DIR writes; `git -C %s config core.bare false` repairs it", clone, clone)
}

// BareLock is the lock a write of the clone's config takes: config.lock in
// its .git folder, which a repair never removes and never writes over.
func BareLock(clone string) string { return filepath.Join(clone, ".git", "config.lock") }
