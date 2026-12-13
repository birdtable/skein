package gitread

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// ArmReads is what deciding a clone's hooks reads of git, never running
// hatch or a hook: lifecycle.HookReads over this package. Home is
// the person's home folder, where git reads their global config.
type ArmReads struct{ Home string }

// Cloned is whether main is there.
func (ArmReads) Cloned(main string) bool {
	_, err := os.Stat(main)
	return err == nil
}

// Default is origin's default branch as the clone names it, origin/main,
// and the commit it is at, in one read; "" where origin/HEAD is not set.
func (ArmReads) Default(ctx context.Context, main string) (name, at string, err error) {
	return Default(ctx, main)
}

// HooksOnRef is the first of folders that ref holds as a folder, in the
// order given, read from the clone's objects with nothing checked out; ""
// where it holds none of them.
func (ArmReads) HooksOnRef(ctx context.Context, clone, ref string, folders []string) (string, error) {
	if ref == "" || strings.HasPrefix(ref, "-") {
		return "", nil
	}
	files, err := within(ctx, ShortTimeout(), "ls-tree", func(ctx context.Context, g *gitrun.Git) ([]gitrun.Entry, error) {
		return g.Files(ctx, folder(clone), ref)
	})
	if err != nil {
		return "", err
	}
	trees := map[string]bool{}
	for _, e := range files {
		for _, f := range folders {
			if strings.HasPrefix(e.Path, strings.TrimSuffix(f, "/")+"/") {
				trees[f] = true
			}
		}
	}
	for _, f := range folders {
		if trees[f] {
			return f, nil
		}
	}
	return "", nil
}

// Managers is the folder git in dir runs hooks from, and the hook managers
// whose shims are in it, read and never run.
func (a ArmReads) Managers(ctx context.Context, dir string) (string, []string, error) {
	h, err := ReadHooks(ctx, a.Home, dir)
	if err != nil {
		return "", nil, err
	}
	var out []string
	for _, k := range h.Hooks {
		if k.Manager != "" {
			out = append(out, k.Manager)
		}
	}
	return h.Dir, out, nil
}

// PointsArmed is whether git in dir runs its hooks from the folder hatch
// arms, read as the config holds it and never by running hatch: status's
// cheap reading. where is the folder git runs them from.
func (a ArmReads) PointsArmed(ctx context.Context, dir string) (ok bool, where string, err error) {
	where, err = hooksFolder(ctx, a.Home, dir)
	if err != nil {
		return false, "", err
	}
	common, err := CommonDir(ctx, dir)
	if err != nil {
		return false, where, err
	}
	return resolved(where) == resolved(filepath.Join(common, workspace.ArmedFolder)), where, nil
}

// resolved is p with its links resolved where it is there to resolve: a
// clone under /tmp is /private/tmp to one reader and not to another.
func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}
