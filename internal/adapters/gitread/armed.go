package gitread

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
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
// Kept on the clone's git files (gitFiles).
func (ArmReads) Default(ctx context.Context, main string) (name, at string, err error) {
	d, err := keptIn(&defaults, "default", main, main, nil, func() (defaultRead, error) {
		name, at, err := Default(ctx, main)
		return defaultRead{name, at}, err
	})
	return d.Name, d.At, err
}

// defaultRead is Default's answer.
type defaultRead struct{ Name, At string }

// HooksOnRef is the first of folders that ref holds as a folder, in the
// order given, read from the clone's objects with nothing checked out; ""
// where it holds none of them.
// Kept on the clone's git files and ref's own.
func (ArmReads) HooksOnRef(ctx context.Context, clone, ref string, folders []string) (string, error) {
	if ref == "" || strings.HasPrefix(ref, "-") {
		return "", nil
	}
	_, common := gitDirs(clone)
	key := clone + "\x00" + ref + "\x00" + strings.Join(folders, "\x00")
	return keptIn(&onRefs, "hooks-on-ref", key, clone, []string{filepath.Join(common, filepath.FromSlash(ref))}, func() (string, error) {
		return hooksOnRef(ctx, clone, ref, folders)
	})
}

// hooksOnRef is HooksOnRef read from git.
func hooksOnRef(ctx context.Context, clone, ref string, folders []string) (string, error) {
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
// Kept on the clone's git files and the account's own git config, and on
// disk only where none of them includes another file, whose change no stat
// of these would show.
func (a ArmReads) PointsArmed(ctx context.Context, dir string) (ok bool, where string, err error) {
	var global []string
	if a.Home != "" {
		global = []string{filepath.Join(a.Home, ".gitconfig"), filepath.Join(a.Home, ".config", "git", "config")}
	}
	key, more := a.Home+"\x00"+dir, append(global, worktreeConfig(dir))
	p, err := pointed.Get(key, onDisk("points", key, func(pointsRead) bool { return !includes(dir, global) }, func(began time.Time) (pointsRead, fingerprint.Print, error) {
		before := fingerprint.Begin(os.Stat, began, append(gitFiles(dir), more...))
		ok, where, err := a.pointsArmed(ctx, dir)
		if err != nil {
			return pointsRead{}, fingerprint.Print{}, err
		}
		return pointsRead{ok, where}, before.Take(nil), nil
	}))
	return p.OK, p.Where, err
}

// pointsRead is PointsArmed's answer.
type pointsRead struct {
	OK    bool
	Where string
}

// pointsArmed is PointsArmed read from git.
func (a ArmReads) pointsArmed(ctx context.Context, dir string) (ok bool, where string, err error) {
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
