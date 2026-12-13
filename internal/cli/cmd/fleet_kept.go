package cmd

// What a long-lived process keeps of a project between its commands, as the
// Engine's worker serves log now, send and status one after another: the
// config tree while its files stand, and which launcher each agent and kind
// names. The launchers themselves are made for each command.

import (
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/paths"
)

var (
	// keptTrees is every tree this process read for a fleet, each kept while
	// the files it came from stand (config.Kept).
	keptTrees config.Kept //nolint:gochecknoglobals // the process's own memory of what it read, guarded inside
	// keptPicks is the launcher picks of the tree read last.
	keptPicks struct { //nolint:gochecknoglobals // the process's own memory of what it read, guarded by its mutex
		sync.Mutex
		tree  *config.Tree
		picks launcherPicks
	}
)

// keptTree is loadTree through keptTrees: the tree read before, while no
// file it was read from has changed.
func keptTree(d paths.Dirs, file string) (*config.Tree, int) {
	return treeBy(d, file, keptTrees.Load)
}

// launcherPicks is which launcher each agent and each kind's instances
// name, and every name, the project's first. Read only once made.
type launcherPicks struct {
	agents, kinds map[string]string
	names         []string
}

// picksOf is t's launcher picks, made once for each tree.
func picksOf(t *config.Tree) launcherPicks {
	keptPicks.Lock()
	defer keptPicks.Unlock()
	if keptPicks.tree != t {
		keptPicks.tree, keptPicks.picks = t, picking(t)
	}
	return keptPicks.picks
}

// picking resolves every agent and kind of t for its launcher. An agent and
// a kind may share a name: an agent's is its own, and a kind's is its
// instances'.
func picking(t *config.Tree) launcherPicks {
	f := t.Formation
	p := launcherPicks{agents: map[string]string{}, kinds: map[string]string{}, names: []string{f.Launcher}}
	for _, set := range []struct {
		names []string
		into  map[string]string
	}{{t.Agents(), p.agents}, {t.Kinds(), p.kinds}} {
		for _, n := range set.names {
			e, err := t.Resolve(n)
			if err != nil {
				continue
			}
			name := e.LauncherOr(f.Launcher)
			set.into[n] = name
			if !slices.Contains(p.names, name) {
				p.names = append(p.names, name)
			}
		}
	}
	return p
}
