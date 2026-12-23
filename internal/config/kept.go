package config

import (
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// trees is every tree this process loaded through LoadKept, each kept while
// the files it came from stand: the Engine's worker serves command after
// command on one, and plans round after round.
var trees keeper //nolint:gochecknoglobals // the process's memory of what it read, guarded inside

// LoadKept is Load of p, or the tree an earlier LoadKept of p read where
// every file it was read from, and every folder it listed or looked in,
// reads as it did then (Tree.Fingerprint). The tree is shared with every
// other caller of LoadKept, so none may change it: a caller that changes a
// tree takes Load's. A kept tree resolves each agent once, and hands each
// caller of Resolve a copy of its own. A roster handed in as p.Source is
// read every time, and so is one that does not load.
func LoadKept(p Paths) (*Tree, error) { return trees.load(p) }

// keeper keeps loaded trees by what each load was asked, each with the
// print of its files: a file changed within fingerprint.Settle of the read
// is one whose next change may keep its size and its time, so a tree read
// from one is handed back once and never kept.
type keeper struct {
	fingerprint.Kept[keptKey, *Tree]
}

// keptKey is what a load was asked: the same roster with another machine
// file, or other folders, is another tree.
type keptKey struct {
	roster, machine string
	dirs            paths.Dirs
}

func (k *keeper) load(p Paths) (*Tree, error) {
	if p.Source != nil {
		return Load(p)
	}
	return k.Get(keptKey{roster: p.Roster, machine: p.Machine, dirs: p.Dirs}, func(time.Time) (*Tree, fingerprint.Print, error) {
		d, err := read(p)
		if err != nil {
			return nil, fingerprint.Print{}, err
		}
		d.Kept = true
		t, err := BuildTree(d)
		if err != nil {
			return nil, fingerprint.Print{}, err
		}
		return t, d.Print, nil
	})
}

// Fingerprint is a tree's print: fingerprint.Print, under the config's name.
type Fingerprint = fingerprint.Print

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
