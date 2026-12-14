package prune

import (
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
// rest: a folder deleted or no longer planned is forgotten.
func (w *Weights) Save(state string) error {
	out := make(map[string]agentdir.Weighed, len(w.seen))
	for p := range w.seen {
		if k, ok := w.kept[p]; ok {
			out[p] = k
		}
	}
	return agentdir.SaveWeights(state, out)
}

// keepSoFar keeps every weight held, the last run's not yet weighed this run
// too, once saveEvery fresh walks have passed since the last keep. A keep
// that fails is tried again at the next, and Save says it at the end.
func (w *Weights) keepSoFar() {
	if w.since++; w.state == "" || w.since < saveEvery {
		return
	}
	w.since = 0
	_ = agentdir.SaveWeights(w.state, w.kept) //nolint:errcheck // tried again saveEvery walks on, and Save at the run's end says a failure
}

// Weigh is path's weight: the kept one where path is a folder whose own
// entry is unchanged within keptFor (kept true), else a fresh walk, kept
// for the next run. A file is weighed fresh: its entry is its weight.
func (w *Weights) Weigh(path string) (weight agentdir.Weight, kept bool, err error) {
	if w.kept == nil {
		w.kept, w.seen = map[string]agentdir.Weighed{}, map[string]bool{}
	}
	mod, size, dir, err := agentdir.Stamp(path)
	if err != nil {
		return agentdir.Weight{}, false, err
	}
	if !dir {
		wt, err := agentdir.Weigh(path)
		return wt, false, err
	}
	w.seen[path] = true
	if k, ok := w.kept[path]; ok && k.Mod.Equal(mod) && k.Size == size && w.now.Sub(k.At) < keptFor {
		w.Reused++
		return k.Weight, true, nil
	}
	wt, err := agentdir.Weigh(path)
	if err != nil {
		delete(w.kept, path)
		return agentdir.Weight{}, false, err
	}
	w.Walked++
	w.kept[path] = agentdir.Weighed{Weight: wt, Mod: mod, Size: size, At: w.now}
	w.keepSoFar()
	return wt, false, nil
}
