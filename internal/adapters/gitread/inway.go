package gitread

// What keeps a checkout's fast-forward back: the paths the incoming commits
// write, against what the checkout has at them that no commit holds.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
)

// readInWay fills l's Edited and Untracked, for a clone behind with no commit
// of its own. Only such a clone can fast-forward, so any other has neither. In
// a shallow clone, whose incoming paths gitrun does not list, every change is
// in the way (Shallow).
func (l *Lag) readInWay(ctx context.Context, limit time.Duration, clone string) error {
	if l.Behind == 0 || l.Ahead > 0 {
		return nil
	}
	incoming, err := names(ctx, clone, "HEAD", DefaultRef)
	if nr, ok := errors.AsType[*gitrun.NotReady](err); ok && nr.Reason == gitrun.Shallow {
		l.Shallow, l.Edited = true, l.Dirty
		return nil
	}
	if err != nil {
		return err
	}
	for _, p := range l.Dirty {
		if slices.Contains(incoming, p) {
			l.Edited = append(l.Edited, p)
		}
	}
	v := verb("ls-files", words("ls-files", "-z")...)
	v.Objects = true // a sparse index reads a tree to list its entries
	out, err := git(ctx, limit, clone, v)
	if err != nil {
		return err
	}
	held := index{clone: clone, paths: map[string]bool{}}
	for p := range strings.SplitSeq(string(out), "\x00") {
		held.paths[p] = true
	}
	for _, p := range incoming {
		at, err := held.untrackedAt(p)
		if err != nil {
			return fmt.Errorf("what is in the way of a fast-forward: %w", err)
		}
		if at != "" && !slices.Contains(l.InWay(), at) {
			l.Untracked = append(l.Untracked, at)
		}
	}
	return nil
}

// index is the paths git tracks in clone's checkout. A tracked file that
// stands where the incoming commits write something else is one they take out,
// and git's to remove; anything else there no commit holds. git refuses to
// write over that, but not over an ignored file, which it replaces without a
// word, so each path is looked at here.
type index struct {
	clone string
	paths map[string]bool
}

// untrackedAt is what git does not track and stands where p is to be written,
// "" for nothing: a file where p's folder goes, p itself, or p for a folder
// that holds such a file.
func (x index) untrackedAt(p string) (string, error) {
	parts := strings.Split(p, "/")
	for i := range parts {
		rel := strings.Join(parts[:i+1], "/")
		st, err := os.Lstat(x.onDisk(rel))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", nil
		case err != nil:
			return "", err
		case !st.IsDir() && x.tracks(rel, st):
			return "", nil
		case !st.IsDir():
			return rel, nil
		}
	}
	found := ""
	err := filepath.WalkDir(x.onDisk(p), func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(x.onDisk(p), at)
		if err != nil || x.paths[path.Join(p, filepath.ToSlash(rel))] {
			return err
		}
		found = p
		return fs.SkipAll
	})
	return found, err
}

func (x index) onDisk(rel string) string { return filepath.Join(x.clone, filepath.FromSlash(rel)) }

// tracks is whether git tracks the file st at rel: by its name, or by one that
// differs in case alone where the disk holds one file for both, as a pushed
// rename of README.md to readme.md finds it on Windows and macOS.
func (x index) tracks(rel string, st fs.FileInfo) bool {
	if x.paths[rel] {
		return true
	}
	for p := range x.paths {
		if strings.EqualFold(p, rel) {
			if other, err := os.Lstat(x.onDisk(p)); err == nil && os.SameFile(other, st) {
				return true
			}
		}
	}
	return false
}

// InWay are the paths a fast-forward waits on: Edited, then Untracked.
func (l Lag) InWay() []string { return slices.Concat(l.Edited, l.Untracked) }

// Edits is l's changed tracked paths as a line says them, "" for none.
func (l Lag) Edits() string {
	if len(l.Dirty) == 0 {
		return ""
	}
	return are(l.Dirty) + " changed and not committed"
}

// waits are the words for what l's fast-forward waits on.
func (l Lag) waits() []string {
	var why []string
	switch {
	case l.Diverged() && len(l.Dirty) > 0:
		why = append(why, l.Edits())
	case l.Shallow && len(l.Edited) > 0:
		why = append(why, l.Edits()+", and a shallow clone does not say what the incoming commits change")
	case len(l.Edited) > 0:
		why = append(why, are(l.Edited)+" changed and not committed, and the incoming commits change "+them(l.Edited)+" too")
	}
	if len(l.Untracked) > 0 {
		why = append(why, are(l.Untracked)+" not tracked, and the incoming commits write there")
	}
	return why
}

// are is paths and their verb: "a is", "a, b are".
func are(paths []string) string {
	if len(paths) == 1 {
		return paths[0] + " is"
	}
	return strings.Join(paths, ", ") + " are"
}

// them is the pronoun for paths.
func them(paths []string) string {
	if len(paths) == 1 {
		return "it"
	}
	return "them"
}
