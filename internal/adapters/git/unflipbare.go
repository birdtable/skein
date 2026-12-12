package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// UnflipBare sets core.bare back to false in clone's own config, as git
// config --local core.bare false does and nothing more, for a fleet clone
// that has a work tree and was written bare by a repo's own hook or test
// (gitread.BareWithWorkTree). The caller has read that just before. It
// never runs while another git holds lock, the clone's config.lock: it
// tries once, and a lock that is there, or that git meets, is
// workspace.ErrLocked, left as it is for a later round. It never removes
// the lock and never waits for it.
func (w Writer) UnflipBare(ctx context.Context, clone, lock string) error {
	argv, err := UnflipBareArgv(clone)
	if err != nil {
		return err
	}
	if lockHeld(lock) {
		return fmt.Errorf("another git holds %s: %w", lock, workspace.ErrLocked)
	}
	var runErr error
	if w.Run != nil {
		_, runErr = w.Run(ctx, argv)
	} else {
		runErr = unflipBare(ctx, clone)
	}
	if runErr != nil && strings.Contains(runErr.Error(), "config.lock") {
		return fmt.Errorf("another git holds %s: %w", lock, workspace.ErrLocked)
	}
	return runErr
}

// UnflipBareArgv is the git command line that sets clone's core.bare to
// false, with the repository's hooks off.
func UnflipBareArgv(clone string) ([]string, error) {
	if clone == "" || strings.HasPrefix(clone, "-") {
		return nil, fmt.Errorf("%q is not a clone's folder", clone)
	}
	return append(hooksOff(), "-C", clone, "config", "--local", "core.bare", "false"), nil
}

// unflipBare runs UnflipBareArgv's command in clone.
func unflipBare(ctx context.Context, clone string) error {
	c, err := path(clone)
	if err != nil {
		return err
	}
	// NoAccount: the write is one key of the clone's own config
	v := gitrun.Verb{Name: "config-bare", Args: words("config", "--local", "core.bare", "false"), NoAccount: true}
	return write(ctx, "config core.bare", c.String(), v, nil)
}

// Flipped is workspace.GitWrite's Flipped: a clone with a .git folder of
// its own, so a work tree, whose own config says core.bare = true. It reads
// the file and runs no git: a bare mirror has no .git folder, and a
// worktree's .git is a file, so neither is read as one.
func (Writer) Flipped(_ context.Context, clone string) bool {
	if st, err := os.Stat(filepath.Join(clone, ".git")); err != nil || !st.IsDir() {
		return false
	}
	b, err := os.ReadFile(filepath.Join(clone, ".git/config")) //nolint:gosec // the clone's own config
	if err != nil {
		return false
	}
	core := false
	for l := range strings.SplitSeq(string(b), "\n") {
		l = strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "["):
			core = strings.EqualFold(strings.ReplaceAll(l, " ", ""), "[core]")
		case core:
			k, v, ok := strings.Cut(l, "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "bare") && strings.EqualFold(strings.TrimSpace(v), "true") {
				return true
			}
		}
	}
	return false
}
