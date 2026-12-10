package process

import "github.com/birdtable/skein/internal/kernel/spec"

// Keeping is each listed fleet's keeping state as the workers last said it:
// kept, or held after too many ends, with its last round. None is said by an
// engine that runs no worker.
func (f *Fleets) Keeping() []spec.Keeping {
	if f.keeping == nil {
		return []spec.Keeping{}
	}
	return f.keeping.All()
}
