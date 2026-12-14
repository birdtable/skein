package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Kept is the trees of a long-lived process, as the Engine's worker serves
// command after command: Load reads a roster once and hands back the same
// Tree while every file it was read from, and every folder it listed or
// looked in, reads as it did then. A Tree is read only once loaded, so the
// commands share it.
//
// A file changed within settle of the read is one whose next change may
// keep its size and its time, so a tree read from one is handed back once
// and never kept.
type Kept struct {
	mu sync.Mutex
	by map[keptKey]*keptTree
}

// settle is how near a file's time may be to its read and the tree read
// from it still be kept: a filesystem's clock may tick in whole seconds.
const settle = 2 * time.Second

// keptKey is what a load was asked: the same roster with another machine
// file, or other folders, is another tree.
type keptKey struct {
	roster, machine string
	dirs            paths.Dirs
}

type keptTree struct {
	tree *Tree
	seen []seen
}

// seen is one path as a load found it: there or not, and for a file its
// size, time and mode.
type seen struct {
	path  string
	there bool
	size  int64
	mod   time.Time
	mode  fs.FileMode
}

// Load is config.Load of p, or the tree an earlier Load of p read where
// nothing it was read from has changed since. A roster handed in as
// p.Source is read every time, and so is one that does not load.
func (k *Kept) Load(p Paths) (*Tree, error) {
	if p.Source != nil {
		return Load(p)
	}
	key := keptKey{roster: p.Roster, machine: p.Machine, dirs: p.Dirs}
	k.mu.Lock()
	was := k.by[key]
	k.mu.Unlock()
	if was != nil && unchanged(was.seen) {
		return was.tree, nil
	}
	began := time.Now()
	t, err := Load(p)
	if err != nil {
		return nil, err
	}
	now := look(t.watched(p))
	k.mu.Lock()
	defer k.mu.Unlock()
	if settled(now, began) {
		if k.by == nil {
			k.by = map[keptKey]*keptTree{}
		}
		k.by[key] = &keptTree{tree: t, seen: now}
	} else {
		delete(k.by, key)
	}
	return t, nil
}

// watched is every path the load of t from p read or looked for: each file
// it read, machine.toml where it is and where formation reads its clones
// from, there or not, and the folders whose listing it read or in which it
// looked for a file, so a file added or taken away there is a change.
func (t *Tree) watched(p Paths) []string {
	out := make([]string, 0, len(t.files)+8)
	for _, s := range t.files {
		out = append(out, s.path)
	}
	out = append(out, p.Roster, t.dir, filepath.Join(t.dir, KindsDir), filepath.Join(t.dir, AgentsDir))
	if p.Machine != "" {
		out = append(out, p.Machine, filepath.Dir(p.Machine))
	}
	if p.Dirs.Config != "" {
		out = append(out, filepath.Join(p.Dirs.Config, "machine.toml"), p.Dirs.Config)
	}
	return out
}

// look is each of ps as it is now.
func look(ps []string) []seen {
	out := make([]seen, len(ps))
	for i, p := range ps {
		out[i] = lookAt(p)
	}
	return out
}

func lookAt(p string) seen {
	st, err := os.Stat(p)
	if err != nil {
		return seen{path: p}
	}
	return seen{path: p, there: true, size: st.Size(), mod: st.ModTime(), mode: st.Mode()}
}

// unchanged is whether every path reads as it did.
func unchanged(was []seen) bool {
	for _, s := range was {
		if now := lookAt(s.path); now.there != s.there || now.size != s.size || !now.mod.Equal(s.mod) || now.mode != s.mode {
			return false
		}
	}
	return true
}

// settled is whether no path seen changed within settle of began, the
// moment its read started, nor after it.
func settled(ss []seen, began time.Time) bool {
	for _, s := range ss {
		if s.there && !s.mod.Before(began.Add(-settle)) {
			return false
		}
	}
	return true
}
