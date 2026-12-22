package config

import (
	"path/filepath"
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
		t, err := Load(p)
		if err != nil {
			return nil, fingerprint.Print{}, err
		}
		t.keep()
		return t, t.print, nil
	})
}

// Fingerprint is the print of every path the load of t read or looked for,
// taken as the load ended: Moved names the first that no longer reads as it
// did, and a print of a file changed within fingerprint.Settle of the load
// has moved until it is read again. A round's watch starts a round on it, and
// LoadKept reads the tree again on it.
func (t *Tree) Fingerprint() Fingerprint { return t.print }

// Fingerprint is a tree's print: fingerprint.Print, under the config's name.
type Fingerprint = fingerprint.Print

// watched is every path the load of t from p read or looked for: each file
// it read, each instruction file beside them, machine.toml where it is and
// where formation reads its clones from and the machine.md beside it, there
// or not, and the roster's folders, whose listing it read or in which it
// looked for a file, so a file added or taken away there is a change.
func (t *Tree) watched(p Paths) []string {
	out := make([]string, 0, len(t.files)+len(t.kinds)+len(t.agentMD)+len(t.cards)+10)
	for _, s := range t.files {
		out = append(out, s.path)
	}
	out = append(out, p.Roster, t.dir, filepath.Join(t.dir, KindsDir), filepath.Join(t.dir, AgentsDir))
	for _, md := range []string{t.machineMD, t.projectMD} {
		if md != "" {
			out = append(out, md)
		}
	}
	for _, k := range sortedKeys(t.kinds) {
		if md := t.kinds[k].md; md != "" {
			out = append(out, filepath.Join(t.dir, md))
		}
	}
	for _, set := range []map[string]string{t.agentMD, t.cards} {
		for _, a := range sortedKeys(set) {
			out = append(out, filepath.Join(t.dir, set[a]))
		}
	}
	// the two files by name, never their folder: on Windows it holds skein's
	// state, cache and plugins too, so skein's own writes would move it
	if p.Machine != "" {
		out = append(out, p.Machine, filepath.Join(filepath.Dir(p.Machine), MachineMD))
	}
	if p.Dirs.Config != "" {
		out = append(out, filepath.Join(p.Dirs.Config, "machine.toml"))
	}
	return out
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
