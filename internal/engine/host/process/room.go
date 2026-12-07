package process

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Room is what the machine's agents and jobs hold of the things it shares,
// in the machine's database, refused where the engine opened none.
func (f *Fleets) Room() (spec.MachineRoom, error) {
	r, ok := f.machine.(spec.MachineRoom)
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so nothing held is kept")
	}
	return r, nil
}
