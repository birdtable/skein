package gitread

// What a round reads of a clone again and again, kept with the stats of the
// git files its answer rests on (kernel/fingerprint): a round in which no
// ref, no index and no config moved starts no git for them, a fetch that
// brought nothing included. A stat starts no process, where each read here
// starts several. A command, a new process each time, finds them on disk
// (keptdisk.go). What a write needs is read live just before it, never
// from here.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
)

//nolint:gochecknoglobals // the process's own reads of its clones, guarded inside
var (
	tops     fingerprint.Kept[string, topRead]
	lags     fingerprint.Kept[string, Lag]
	defaults fingerprint.Kept[string, defaultRead]
	onRefs   fingerprint.Kept[string, string]
	pointed  fingerprint.Kept[string, pointsRead]
)

// keptIn is read's answer kept in k by key, on the stats of the git files of
// the clone at dir and of more, in this process and, under kind, on disk
// (KeepIn): a failed read is not kept.
func keptIn[V any](k *fingerprint.Kept[string, V], kind, key, dir string, more []string, read func() (V, error)) (V, error) {
	return k.Get(key, onDisk(kind, key, always[V], func(began time.Time) (V, fingerprint.Print, error) {
		before := fingerprint.Begin(os.Stat, began, append(gitFiles(dir), more...))
		v, err := read()
		if err != nil {
			return v, fingerprint.Print{}, err
		}
		return v, before.Take(nil), nil
	}))
}

// topRead is a folder's Toplevel as read: a folder in no repository is an
// answer too, and kept as one.
type topRead struct {
	Top  string
	None bool // it is in no repository
}

// KeptToplevel is Toplevel of dir, read again only once dir, or the git
// folder of the clone it answered, no longer stats as it did. A folder in
// no repository is kept as ErrNotARepo while dir and the folders above it
// stand; any other failure is not kept.
func KeptToplevel(ctx context.Context, dir string) (string, error) {
	r, err := tops.Get(dir, onDisk("top", dir, always[topRead], func(began time.Time) (topRead, fingerprint.Print, error) {
		before := fingerprint.Begin(os.Stat, began, above(dir))
		top, err := Toplevel(ctx, dir)
		switch {
		case errors.Is(err, ErrNotARepo):
			return topRead{None: true}, before.Take(nil), nil
		case err != nil:
			return topRead{}, fingerprint.Print{}, err
		}
		return topRead{Top: top}, before.Take(append([]string{dir}, gitFiles(top)...)), nil
	}))
	if err != nil {
		return "", err
	}
	if r.None {
		return "", fmt.Errorf("%s: %w", dir, ErrNotARepo)
	}
	return r.Top, nil
}

// KeptLag is LagOf clone, read again only once one of the git files it
// rests on moves (gitFiles): HEAD, the branch and the default branch's
// refs, packed refs, the index and the config. A tracked
// file changed in the work tree and not staged moves none of them, so the
// Lag's Dirty may lag until the index or a ref moves; the fast-forward that
// acts on a Lag reads the clone live first. What is in the way of one is read
// each time, so a file moved out of it is not said to be there. Only a
// clone in step with nothing changed is kept on disk: what a clone has
// changed, and what is in the way of one that is behind, is said, and a
// command would say an old one for as long as no ref moved. A failed read is
// not kept.
func KeptLag(ctx context.Context, clone string) (Lag, error) {
	return lags.Get(clone, onDisk("lag", clone, func(l Lag) bool { return l.Behind == 0 && len(l.Dirty) == 0 }, func(began time.Time) (Lag, fingerprint.Print, error) {
		before := fingerprint.Begin(os.Stat, began, gitFiles(clone))
		l, err := LagOf(ctx, clone)
		if err != nil {
			return Lag{}, fingerprint.Print{}, err
		}
		if l.Merging || len(l.InWay()) > 0 {
			return l, fingerprint.Print{}, nil
		}
		return l, before.Take(nil), nil
	}))
}

// KeptCounts is how many reads of the kept clone facts were answered from
// what was kept, here or on disk (hits), and how many ran git (misses).
func KeptCounts() (hits, misses int64) {
	for _, c := range []func() (int64, int64){tops.Counts, lags.Counts, defaults.Counts, onRefs.Counts, pointed.Counts, holds.Counts} {
		h, m := c()
		hits, misses = hits+h, misses+m
	}
	n := diskHits.Load()
	return hits + n, misses - n
}

// above is dir and the .git of dir and of each folder above it: a .git
// made in any of them puts dir in a repository.
func above(dir string) []string {
	out := []string{dir}
	for d := dir; ; d = filepath.Dir(d) {
		out = append(out, filepath.Join(d, ".git"))
		if filepath.Dir(d) == d {
			return out
		}
	}
}

// gitFiles are the files of the clone at top whose stats move when its
// refs, its index or its config do: the clone's folder and its .git, HEAD
// and the branch it names, the remote's HEAD and the branch that names,
// packed refs, the index, the config, and the folders a new ref is written
// in. A work tree whose .git is a file names its own git folder, and its
// refs live in the common one. FETCH_HEAD is not among them: every fetch
// rewrites it, one that brought nothing too, and a fetch that moved a ref
// moves that ref's file or its folder, so the watch's fetch of its roster
// clone each few minutes read every fact again for nothing.
func gitFiles(top string) []string {
	gitDir, common := gitDirs(top)
	out := []string{top, filepath.Join(top, ".git"), gitDir,
		filepath.Join(gitDir, "HEAD"), filepath.Join(gitDir, "index"),
		filepath.Join(common, "config"), filepath.Join(common, "packed-refs"),
		filepath.Join(common, "refs", "heads"), filepath.Join(common, "refs", "remotes", "origin"),
		filepath.Join(common, "refs", "remotes", "origin", "HEAD")}
	for _, head := range []string{filepath.Join(gitDir, "HEAD"), filepath.Join(common, "refs", "remotes", "origin", "HEAD")} {
		if ref := symref(head); ref != "" {
			out = append(out, filepath.Join(common, filepath.FromSlash(ref)))
		}
	}
	return out
}

// gitDirs is top's own git folder and the common one its refs live in:
// both top/.git for a clone, and for a work tree the folder its .git file
// names and the one that folder's commondir names.
func gitDirs(top string) (gitDir, common string) {
	dot := filepath.Join(top, ".git")
	b, err := os.ReadFile(dot) //nolint:gosec // the clone's own .git file
	if err != nil {
		return dot, dot // a folder, or nothing: stat'd as it is
	}
	gitDir = strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(top, gitDir)
	}
	common = gitDir
	if c, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil { //nolint:gosec // git's own file
		common = strings.TrimSpace(string(c))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitDir, common)
		}
	}
	return filepath.Clean(gitDir), filepath.Clean(common)
}

// symref is the ref a symbolic ref's file names, "refs/heads/main", or ""
// for a file that names none: a detached HEAD, or no file.
func symref(path string) string {
	b, err := os.ReadFile(path) //nolint:gosec // git's own file
	if err != nil {
		return ""
	}
	ref, ok := bytes.CutPrefix(bytes.TrimSpace(b), []byte("ref: "))
	if !ok {
		return ""
	}
	return string(ref)
}
