package config

import (
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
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
		t, err := domainroster.BuildTree(d)
		if err != nil {
			return nil, fingerprint.Print{}, err
		}
		return t, d.Print, nil
	})
}

// Fingerprint is a tree's print: fingerprint.Print, under the config's name.
type Fingerprint = fingerprint.Print
