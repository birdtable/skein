// Package agentdir is the store of skein's agents' folders in its state,
// <state>/<project>/agents/<agent>: what is in one, what it
// weighs and when it was last written, the repositories in it, and its
// removal. It decides nothing: what may go is app/prune's.
package agentdir

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-files/treesum"
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/folder"
)

// An Entry is one name in a folder.
type Entry struct {
	Name string
	Dir  bool
}

// List is what dir holds; a dir that is not there holds nothing.
func List(dir string) ([]Entry, error) {
	ents, err := folder.Entries(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(ents))
	for i, e := range ents {
		out[i] = Entry{Name: e.Name(), Dir: e.IsDir()}
	}
	return out, nil
}

// A Weight is what one walk of a path reads: the sum of its files' lengths, a
// hard link's for each name it has, when it was last written, and each folder
// in it that holds a .git, a repository's folder or a worktree's file. The disk
// it takes is Size's, a walk of its own that opens each file on Windows and
// can't be ended part way.
type Weight struct {
	Bytes   int64
	Touched time.Time
	Repos   []string
}

// Weigh is path's Weight, from one walk, never following a link. The walk ends with ctx, and its error is then
// ctx's.
func Weigh(ctx context.Context, path string) (Weight, error) {
	var w Weight
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err := errors.Join(ctx.Err(), err); err != nil {
			return err
		}
		if d.Name() == ".git" {
			w.Repos = append(w.Repos, filepath.Dir(p))
		}
		if d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		w.Bytes += fi.Size()
		if fi.ModTime().After(w.Touched) {
			w.Touched = fi.ModTime()
		}
		return nil
	})
	if err != nil {
		return Weight{}, err
	}
	if w.Touched.IsZero() {
		fi, err := os.Lstat(path)
		if err != nil {
			return Weight{}, err
		}
		w.Touched = fi.ModTime()
	}
	return w, nil
}

// A Sized is what a path takes on the disk. AtLeast is set when it holds
// more entries than the cap, so Bytes is only what was walked.
type Sized struct {
	Bytes   int64
	Entries int
	AtLeast bool
}

// Size reads path through go-files' treesum.TreeSize, walking at most
// maxEntries entries of a folder.
func Size(path string, maxEntries int) (Sized, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return Sized{}, err
	}
	if !fi.IsDir() {
		return Sized{Bytes: fi.Size(), Entries: 1}, nil
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return Sized{}, err
	}
	defer root.Close() //nolint:errcheck // a failed close changes nothing that was read or removed
	u, err := treesum.TreeSize(root, filepath.Base(path), maxEntries)
	over := errors.Is(err, treesum.ErrTooMany)
	if err != nil && !over {
		return Sized{}, err
	}
	return Sized{Bytes: u.Bytes, Entries: u.Entries, AtLeast: over}, nil
}

// Remove deletes path and all it holds through go-files'
// confine.RemoveAllOwned, which follows no link and removes the read-only
// folders Go's module cache leaves.
func Remove(path string) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	defer root.Close() //nolint:errcheck // a failed close changes nothing that was read or removed
	if err := confine.RemoveAllOwned(root, filepath.Base(path)); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Move renames the agent's folder, or an entry of it, from to to: nothing to
// do where from is not there, and refused where to is. A link is moved itself,
// whatever it leads to.
func Move(from, to string) error {
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("%s is there already", to)
	}
	if err := os.Rename(from, to); err != nil { //nolint:forbidigo // a move, not a write: go-files has none (ruled kept)
		return fmt.Errorf("move %s: %w", from, err)
	}
	return nil
}

// pruned is the file in skein's state folder that holds when the Engine's
// prune last ran.
const pruned = "pruned"

// cut is the file beside it that holds when a prune last ended before it was
// done.
const cut = "prune-cut"

// LastPruned is when the Engine's prune last ran, from state's file: zero
// where none has, and an error where the file can't be read.
func LastPruned(state string) (time.Time, error) { return markedAt(state, pruned) }

// MarkPruned writes at as when the Engine's prune last ran, whole, to the
// nanosecond: a wait on the disk floor that began in the same second, before
// it, is not read as one after it.
func MarkPruned(state string, at time.Time) error { return mark(state, pruned, at) }

// LastCut is when a prune last ended before it was done, as LastPruned reads
// its own.
func LastCut(state string) (time.Time, error) { return markedAt(state, cut) }

// MarkCut writes at as when a prune ended before it was done.
func MarkCut(state string, at time.Time) error { return mark(state, cut, at) }

func markedAt(state, name string) (time.Time, error) {
	b, err := os.ReadFile(filepath.Join(state, name)) //nolint:gosec // skein's own file in its state folder
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
}

func mark(state, name string, at time.Time) error {
	return write.File(filepath.Join(state, name), []byte(at.UTC().Format(time.RFC3339Nano)+"\n"), write.Mode(0o600))
}

// pruning is the lock file a running Engine's prune holds in skein's state
// folder, and with ".note" its note: the started mark, which says which
// process took it and when.
const pruning = "pruning"

// ErrPruning is HoldPrune's refusal where another process prunes now.
var ErrPruning = errors.New("another Engine's prune runs")

// HoldPrune takes the machine's one Engine's prune, which every fleet's
// worker may run, and answers its release. Its note is the started mark: a
// prune that dies lets the lock go with its process, and the next to take
// it removes the note it left. Another process's prune is ErrPruning,
// naming it where its note does.
func HoldPrune(state string) (release func(), err error) {
	path := filepath.Join(state, pruning)
	l, err := lock.Take(path, path+".note")
	if lock.IsHeld(err) {
		return nil, fmt.Errorf("%w: %w", ErrPruning, err)
	}
	if err != nil {
		return nil, err
	}
	_ = l.Note(nil)                        //nolint:errcheck // the note is for a message only; the lock is what holds
	return func() { _ = l.Release() }, nil //nolint:errcheck // a lock not let go is let go as the process ends
}
