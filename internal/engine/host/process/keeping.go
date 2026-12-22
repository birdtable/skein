package process

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Keeping is each listed fleet's keeping state as the workers last said it:
// kept, or held after too many ends, with its last round, and its last use
// by a caller and who made it. A fleet that has its worker from a Command
// alone (Reach) is not among them, and none is said by an engine that runs no
// worker.
func (f *Fleets) Keeping() []spec.Keeping {
	if f.keeping == nil {
		return []spec.Keeping{}
	}
	all := f.keeping.All()
	f.mu.Lock()
	defer f.mu.Unlock()
	all = slices.DeleteFunc(all, func(k spec.Keeping) bool { _, ok := f.reached[k.Fleet]; return ok })
	for i := range all {
		if at, ok := f.lastUse[all[i].Fleet]; ok {
			all[i].LastUse, all[i].UsedBy = &at, f.usedBy[all[i].Fleet]
		}
	}
	return all
}
