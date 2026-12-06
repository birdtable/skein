// Package scratch sizes an agent's scratch folder for doctor (G-491): one
// fleet's agents held 6.1 GB in 416,770 files there, and nothing walked
// them. The walk reads each entry as it is (lstat), never follows a link,
// and stops at a counted number of entries. It reads the folder as an
// fs.FS, os.DirFS of it, which the caller hands in: the app touches no file
// itself, and a test hands it any tree. What it could not read, a
// link, a folder it may not open, is told as unread, never as 0, and a walk
// that stopped at its limit says so: its totals are at least what it read.
package scratch

import (
	"cmp"
	"errors"
	"io/fs"
	"path"
	"slices"
)

// MaxEntries is how many entries a walk reads before it stops.
const MaxEntries = 500_000

// largest is how many top-level entries a Size names.
const largest = 3

// An Entry is one top-level entry of the folder, by its name, with what was
// read under it.
type Entry struct {
	Name  string
	Bytes int64
	Files int64
}

// An Unread is a path under the folder, relative to it, the walk did not
// read, and why.
type Unread struct {
	Path string
	Why  string
}

// A Size is what a walk of a scratch folder read: its bytes and files,
// its largest top-level entries, largest first, and what it could not
// read. Truncated is a walk that stopped at its limit, so the totals are at
// least these.
type Size struct {
	Bytes, Files int64
	Largest      []Entry
	Unread       []Unread
	Truncated    bool
}

// Measure walks the scratch folder dir, os.DirFS of it, reading at most
// limit entries (MaxEntries where limit is not above 0). A folder that is
// not there is an empty Size; one that cannot be read at all is the error.
func Measure(dir fs.FS, limit int) (Size, error) {
	if limit <= 0 {
		limit = MaxEntries
	}
	top, err := fs.ReadDir(dir, ".")
	if errors.Is(err, fs.ErrNotExist) {
		return Size{}, nil
	}
	if err != nil {
		return Size{}, err
	}
	w := &walk{fsys: dir, left: limit}
	var entries []Entry
	for _, e := range top {
		if w.stopped() {
			break
		}
		before := w.m
		w.entry(".", e)
		entries = append(entries, Entry{Name: e.Name(), Bytes: w.m.Bytes - before.Bytes, Files: w.m.Files - before.Files})
	}
	slices.SortStableFunc(entries, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name))
	})
	w.m.Largest = entries[:min(largest, len(entries))]
	return w.m, nil
}

// walk is one Measure's state: what it read, and the entries left to read.
type walk struct {
	fsys fs.FS
	m    Size
	left int
}

func (w *walk) stopped() bool {
	if w.left <= 0 {
		w.m.Truncated = true
	}
	return w.m.Truncated
}

// entry reads one entry of the folder parent, by its own type: a link is
// never followed, a folder is read in turn.
func (w *walk) entry(parent string, e fs.DirEntry) {
	if w.stopped() {
		return
	}
	w.left--
	p := path.Join(parent, e.Name())
	switch {
	case e.Type()&fs.ModeSymlink != 0:
		w.m.Unread = append(w.m.Unread, Unread{Path: p, Why: "a link, not followed"})
	case e.IsDir():
		w.dir(p)
	default:
		info, err := e.Info()
		if err != nil {
			w.m.Unread = append(w.m.Unread, Unread{Path: p, Why: err.Error()})
			return
		}
		w.m.Bytes += info.Size()
		w.m.Files++
	}
}

// dir reads the folder p's entries, or tells it unread.
func (w *walk) dir(p string) {
	list, err := fs.ReadDir(w.fsys, p)
	if err != nil {
		w.m.Unread = append(w.m.Unread, Unread{Path: p, Why: err.Error()})
	}
	for _, e := range list {
		w.entry(p, e)
	}
}
