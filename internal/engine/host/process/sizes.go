package process

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Sizes is the databases' sizes, in the machine's database, refused where
// the engine opened none: door's Keeper.
func (f *Fleets) Sizes() (spec.DatabaseSizeReader, error) {
	f.mu.Lock()
	s, ok := f.machine.(spec.DatabaseSizeReader)
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so no database's size is kept")
	}
	return s, nil
}
