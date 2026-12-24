package prune

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
)

// saveEvery is how many fresh walks a run makes between keeping what it
// weighed so far: a prune ended part way, by the round's limit or a restart,
// keeps its walks for the next.
const saveEvery = 100

// keptFor is how long a folder's kept weight is taken without a walk while
// its own entry is unchanged: past it, the folder is walked again whatever
// its entry says.
const keptFor = 7 * 24 * time.Hour

// Weights is the Engine's prune's memory of what it walked, kept in skein's
// state between its runs: a folder whose own entry (its time and size) is
// what it was when last walked, within keptFor, is not walked again.
//
// A folder's entry changes when a name in it is added, removed or renamed,
// not when a file deeper in it is written, so a kept weight can say a folder
// was last touched earlier than it was, and never later. A kept weight can
// only make an item look old enough to go: the plan weighs every such item
// again, fresh, before it decides (agent).
//
// A folder whose walk alone does not end inside a run's whole limit is kept
// as too long, and stays unwalked for keptFor: walked first by every run, it
// would leave none the time for the folders after it.
type Weights struct {
	// Walked and Reused count this run's folders: walked fresh, or taken
	// from the last run's weights.
	Walked, Reused int

	kept  map[string]agentdir.Weighed
	seen  map[string]bool
	now   time.Time
	state string
	since int
}

// Load reads the weights the last run kept, as at now; a file that can't be
// read leaves none, so every folder is walked, and the error says why.
func (w *Weights) Load(state string, now time.Time) error {
	kept, err := agentdir.LoadWeights(state)
	w.kept, w.seen, w.now, w.state, w.Walked, w.Reused, w.since = kept, map[string]bool{}, now, state, 0, 0, 0
	return err
}

// Save keeps the weights of the folders this run weighed, and drops the
// rest: a folder deleted or no longer planned is forgotten. A run that was cut
// (whole false) did not come to every folder, so it keeps the last run's
// weights of those too.
func (w *Weights) Save(state string, whole bool) error {
	if !whole {
		return agentdir.SaveWeights(state, w.kept)
	}
	out := make(map[string]agentdir.Weighed, len(w.seen))
	for p := range w.seen {
		if k, ok := w.kept[p]; ok {
			out[p] = k
		}
	}
	return agentdir.SaveWeights(state, out)
}

// leftOut is a line for each folder this run came to and left out as too long
// to walk, by path: which, and until when.
func (w *Weights) leftOut() []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(w.seen)) {
		if k := w.kept[p]; k.TooLong {
			out = append(out, "the prune leaves out "+p+": "+tooLong(k))
		}
	}
	return out
}

// tooLong is why a folder kept as too long stays, and until when.
func tooLong(k agentdir.Weighed) string {
	return "its walk alone took a prune's whole limit and did not end, so it is not walked again until " + k.At.Add(keptFor).UTC().Format("2 Jan 15:04Z")
}

// keepSoFar keeps every weight held, the last run's not yet weighed this run
// too, once saveEvery fresh walks have passed since the last keep, for a run
// whose process dies. A keep that fails is tried again at the next, and Save
// says it at the end.
func (w *Weights) keepSoFar() {
	if w.since++; w.state == "" || w.since < saveEvery {
		return
	}
	w.since = 0
	_ = agentdir.SaveWeights(w.state, w.kept) //nolint:errcheck // tried again saveEvery walks on, and Save at the run's end says a failure
}

// Weigh is path's weight: the kept one where path is a folder whose own
// entry is unchanged within keptFor (kept true), unless fresh asks for a walk,
// else a fresh walk, kept for the next run. A file is weighed fresh: its entry
// is its weight.
func (w *Weights) Weigh(ctx context.Context, path string, fresh bool) (weight agentdir.Weight, kept bool, err error) {
	if w.kept == nil {
		w.kept, w.seen = map[string]agentdir.Weighed{}, map[string]bool{}
	}
	mod, size, dir, err := agentdir.Stamp(path)
	if err != nil {
		return agentdir.Weight{}, false, err
	}
	if !dir {
		wt, err := agentdir.Weigh(ctx, path)
		return wt, false, err
	}
	w.seen[path] = true
	k, ok := w.kept[path]
	ok = ok && w.now.Sub(k.At) < keptFor
	if ok && k.TooLong {
		return agentdir.Weight{}, false, errors.New(tooLong(k))
	}
	if ok && !fresh && k.Mod.Equal(mod) && k.Size == size {
		w.Reused++
		return k.Weight, true, nil
	}
	wt, err := agentdir.Weigh(ctx, path)
	switch {
	case err == nil:
		w.Walked++
		w.kept[path] = agentdir.Weighed{Weight: wt, Mod: mod, Size: size, At: w.now}
		w.keepSoFar()
	case ctx.Err() == nil:
		delete(w.kept, path)
	case w.Walked == 0 && errors.Is(ctx.Err(), context.DeadlineExceeded):
		// the run's first walk had the whole limit; a stopped Engine's had not
		w.kept[path] = agentdir.Weighed{Mod: mod, Size: size, At: w.now, TooLong: true}
	}
	return wt, false, err
}
