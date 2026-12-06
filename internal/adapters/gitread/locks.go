package gitread

// The lock files git leaves in a repository's folder: index.lock, HEAD.lock,
// a ref's lock. A git stopped while it held one leaves it, empty, and every
// later git that needs it refuses until a person moves it aside (#179). This
// only lists them: whether one is stale is the caller's to say, from the
// process table, and moving one is a person's (R1).

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A Lock is one lock file and when it was last written.
type Lock struct {
	Path string
	Mod  time.Time
}

// CommonDir is the folder git keeps dir's repository in, absolute: a
// worktree's main clone's .git, which holds every worktree's own folder too.
func CommonDir(ctx context.Context, dir string) (string, error) {
	out, err := read(ctx, ShortTimeout(), dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Locks are the lock files under common, a repository's common folder, its
// worktrees' folders among them. objects/ is not walked: git's object
// writes take no lock a checkout waits on, and it is most of the folder.
func Locks(common string) ([]Lock, error) {
	var out []Lock
	err := filepath.WalkDir(common, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p != common && errors.Is(err, fs.ErrNotExist) {
				return nil // gone between the listing and the read
			}
			return err
		}
		if d.IsDir() {
			if p == filepath.Join(common, "objects") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".lock") {
			return nil
		}
		info, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		out = append(out, Lock{Path: p, Mod: info.ModTime()})
		return nil
	})
	return out, err
}
