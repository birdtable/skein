package config

import (
	"io/fs"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// trees is every tree this process loaded through LoadKept, each kept while
// the files it came from stand: the Engine's worker serves command after
// command on one.
var trees keeper //nolint:gochecknoglobals // the process's memory of what it read, guarded inside

// LoadKept is Load of p, or the tree an earlier LoadKept of p read where
// every file it was read from, and every folder it listed or looked in,
// reads as it did then. The tree is shared with every other caller of
// LoadKept, so none may change it: a caller that changes a tree takes Load's.
// A roster handed in as p.Source is read every time, and so is one that
// does not load.
func LoadKept(p Paths) (*Tree, error) { return trees.load(p) }

// keeper keeps loaded trees. A file changed within settle of the read is one
// whose next change may keep its size and its time, so a tree read from one
// is handed back once and never kept.
type keeper struct {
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

func (k *keeper) load(p Paths) (*Tree, error) {
	files, err := spec.WiredConfigFiles()
	if p.Source != nil || err != nil {
		return Load(p)
	}
	key := keptKey{roster: p.Roster, machine: p.Machine, dirs: p.Dirs}
	k.mu.Lock()
	was := k.by[key]
	k.mu.Unlock()
	if was != nil && unchanged(files, was.seen) {
		return was.tree, nil
	}
	began := time.Now()
	t, err := Load(p)
	if err != nil {
		return nil, err
	}
	now := look(files, t.watched(p))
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
func look(files spec.ConfigFiles, ps []string) []seen {
	out := make([]seen, len(ps))
	for i, p := range ps {
		out[i] = lookAt(files, p)
	}
	return out
}

func lookAt(files spec.ConfigFiles, p string) seen {
	st, err := files.Stat(p)
	if err != nil {
		return seen{path: p}
	}
	return seen{path: p, there: true, size: st.Size(), mod: st.ModTime(), mode: st.Mode()}
}

// unchanged is whether every path reads as it did.
func unchanged(files spec.ConfigFiles, was []seen) bool {
	for _, s := range was {
		if now := lookAt(files, s.path); now.there != s.there || now.size != s.size || !now.mod.Equal(s.mod) || now.mode != s.mode {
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

// Launchers is which launcher each agent and each kind's instances name,
// and every name, the project's first. Read only.
type Launchers struct {
	Agents, Kinds map[string]string
	Names         []string
}

// Launchers is t's, resolved once for a loaded tree: each command makes its
// own launchers from it, since a launcher may keep what one command read. A
// Tree made by hand resolves it each time.
func (t *Tree) Launchers() Launchers {
	if t.launchers == nil {
		return t.pickLaunchers()
	}
	return t.launchers()
}

// pickLaunchers resolves every agent and kind of t for its launcher. An
// agent and a kind may share a name: an agent's is its own, and a kind's is
// its instances'.
func (t *Tree) pickLaunchers() Launchers {
	f := t.Formation
	l := Launchers{Agents: map[string]string{}, Kinds: map[string]string{}, Names: []string{f.Launcher}}
	for _, set := range []struct {
		names []string
		into  map[string]string
	}{{t.Agents(), l.Agents}, {t.Kinds(), l.Kinds}} {
		for _, n := range set.names {
			e, err := t.Resolve(n)
			if err != nil {
				continue
			}
			name := e.LauncherOr(f.Launcher)
			set.into[n] = name
			if !slices.Contains(l.Names, name) {
				l.Names = append(l.Names, name)
			}
		}
	}
	return l
}
