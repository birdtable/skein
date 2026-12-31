package rostertree

// The kept tree for a caller that asks again and again and owes the trust
// checks of a load each time: its files are judged, and none is read.

import (
	"errors"
	"io/fs"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LoadJudged is Load of p by the tree LoadKept keeps. A kept tree's print
// holds no owner, no folder above the roster's and not whom the account's
// group holds, so each file the tree was read from is judged again here, with
// every folder on its way, as a load judges it at its read. Where one is
// refused the tree is not used and p is loaded afresh, so what Load says of
// it is said unchanged. No caller may change the tree.
func LoadJudged(p Paths) (*domainroster.Tree, error) { return trees.judged(p) }

// LoadRosterJudged is LoadRoster by the tree LoadJudged answers. A tree that
// does not load is LoadRoster's to say: a kind's file it can't use refuses a
// tree and no roster.
func LoadRosterJudged(d paths.Dirs, path string) (*domainroster.Formation, error) {
	t, err := LoadJudged(Paths{Roster: path, Dirs: d})
	if err != nil {
		return LoadRoster(d, path)
	}
	return t.Formation, nil
}

func (k *keeper) judged(p Paths) (*domainroster.Tree, error) {
	if p.Source != nil {
		return Load(p)
	}
	t, fresh, err := k.get(p)
	if err != nil || fresh || t.asked.stands() {
		return t.tree, err
	}
	return Load(p)
}

// asked is one load's reader, which notes each file it was asked for and
// whether it was there. It is written by its load alone, before the tree is
// kept, and only read after.
type asked struct {
	spec.ConfigFiles
	there map[string]bool
	// unread is whether a file or a folder there was not read. The next load
	// may read it with no print moved, as when its owner is put right.
	unread bool
}

func (a *asked) Read(path string, limit int64) ([]byte, error) {
	b, err := a.ConfigFiles.Read(path, limit)
	there := !errors.Is(err, fs.ErrNotExist)
	was, again := a.there[path]
	a.unread = a.unread || err != nil && there || again && was != there
	a.there[path] = there
	return b, err
}

func (a *asked) List(dir string) ([]string, error) {
	names, err := a.ConfigFiles.List(dir)
	a.unread = a.unread || err != nil && !errors.Is(err, fs.ErrNotExist)
	return names, err
}

// stands is whether a load now would be handed every file a's load was, each
// judged as it is now by one lookup of whom they may belong to.
func (a *asked) stands() bool {
	if a.unread {
		return false
	}
	files, err := oneLoad()
	if err != nil {
		return false
	}
	for path, there := range a.there {
		err := files.Judge(path)
		if there && err != nil || !there && !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	return true
}
