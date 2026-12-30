package prune

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/step"
)

// atOnce is how many items are set aside in one turn of the fleet: a rename
// each, so no start waits long.
const atOnce = 50

// asidePrefix begins the name an item has from its turn to its delete. One
// whose delete never came is in its agent's scratch or tmp as it was, as old
// as it was, and the next prune takes it.
const asidePrefix = ".pruned-"

// Closed is a clean stop's prune, run beside its fleet's rounds: the agent may
// start again while its folder is walked, so nothing goes but in the fleet's
// turn, where no start is claimed, and once Stays has answered there.
type Closed struct {
	// Plan is the plan over the closed agent's folder (ForStopped).
	Plan func(ctx context.Context) ([]Item, error)
	// Turn takes the fleet's turn, false where ctx ended first.
	Turn func(ctx context.Context) (release func(), ok bool)
	// Stays is why nothing more of the folder goes, "" where the agent is
	// still closed. It is asked in each turn, before anything goes.
	Stays func(ctx context.Context) string
}

// noTime is why what a prune did not come to stays.
const noTime = "its time ran out"

// Prune plans the folder and deletes what the plan says goes: what went, what
// could not, and why the rest stays, "" where nothing was left. In a turn an
// item is only renamed, in its own folder; its files, which may be a million,
// are deleted once the turn is let go, so a round never waits on them.
func (c Closed) Prune(ctx context.Context) (gone []Item, failed []string, stays string) {
	walk, end := mostOf(ctx)
	defer end()
	items, err := c.Plan(walk)
	switch {
	case err != nil && walk.Err() != nil:
		stays = noTime // what it had judged still goes
	case err != nil:
		return nil, nil, "its folder could not be read: " + err.Error()
	}
	items = slices.DeleteFunc(items, func(it Item) bool { return !it.Delete })
	for some := range slices.Chunk(items, atOnce) {
		aside, errs, why := c.setAside(ctx, some)
		failed = append(failed, errs...)
		for _, a := range aside {
			if ctx.Err() != nil {
				return gone, failed, noTime
			}
			err := step.Act(ctx, func(context.Context) error { return agentdir.Remove(a.at) })
			if errors.Is(err, step.ErrLeft) {
				return gone, failed, noTime
			}
			if err != nil {
				failed = append(failed, "not deleted: "+err.Error())
				continue
			}
			gone = append(gone, a.Item)
		}
		if why != "" {
			return gone, failed, why
		}
	}
	return gone, failed, stays
}

// An aside is an item out of its agent's way, at the path it is deleted from.
type aside struct {
	Item
	at string
}

// setAside renames items in one turn of the fleet, each in the folder it is
// in, unless Stays says why none goes.
func (c Closed) setAside(ctx context.Context, items []Item) (out []aside, failed []string, stays string) {
	release, ok := c.Turn(ctx)
	if !ok {
		return nil, nil, noTime
	}
	defer release()
	if why := c.Stays(ctx); why != "" {
		return nil, nil, why
	}
	for _, it := range items {
		a := aside{Item: it, at: it.Path}
		if dir, name := filepath.Split(it.Path); !strings.HasPrefix(name, asidePrefix) {
			a.at = filepath.Join(dir, asidePrefix+name)
			err := step.Act(ctx, func(context.Context) error { return agentdir.Move(it.Path, a.at) })
			if errors.Is(err, step.ErrLeft) {
				return out, failed, noTime
			}
			if err != nil {
				failed = append(failed, "not deleted: "+err.Error())
				continue
			}
		}
		out = append(out, a)
	}
	return out, failed, ""
}
