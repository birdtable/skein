package engine

// The Engine's list of fleets as a person's command reaches it: through
// the Engine's door, which keeps it in the machine's database. With the
// Engine down the list is unread (R5), never empty: a command that hands a
// fleet over starts the Engine first, and one that takes a fleet off
// refuses.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DoorList is the list door's Engine keeps, as spec.FleetList; with no
// door, a list every call to which is refused, naming why.
func DoorList(door spec.EngineDoor) spec.FleetList {
	if door == nil {
		return noDoor{}
	}
	return doorList{door: door}
}

// errNoDoor is every call to a list with no door to the Engine.
var errNoDoor = errors.New("this build reaches no Engine, where the list of fleets is kept")

// noDoor is the list of a build with no door to the Engine.
type noDoor struct{}

func (noDoor) Read(context.Context) ([]spec.Fleet, error)     { return nil, errNoDoor }
func (noDoor) Hand(context.Context, spec.Fleet) (bool, error) { return false, errNoDoor }
func (noDoor) Take(context.Context, string) (bool, error)     { return false, errNoDoor }

type doorList struct{ door spec.EngineDoor }

// Read is every fleet the Engine owns, by name, with its roster and its
// worker's environment.
func (l doorList) Read(ctx context.Context) ([]spec.Fleet, error) {
	got, err := l.door.Fleets(ctx)
	if err != nil {
		return nil, err
	}
	return fleetsOf(got), nil
}

// Hand has the Engine own f, and is whether what it owns changed.
func (l doorList) Hand(ctx context.Context, f spec.Fleet) (bool, error) {
	before, err := l.Read(ctx)
	if err != nil {
		return false, err
	}
	got, err := l.door.Own(ctx, f)
	if err != nil {
		return false, err
	}
	return !sameFleets(before, fleetsOf(got)), nil
}

// Take has the Engine let the fleet name go, and is whether it owned it.
func (l doorList) Take(ctx context.Context, name string) (bool, error) {
	_, err := l.door.LetGo(ctx, name)
	if errors.Is(err, spec.ErrEngineNotOwned) {
		return false, nil
	}
	return err == nil, err
}

// fleetsOf is the fleets an answer of the door names.
func fleetsOf(got spec.EngineFleets) []spec.Fleet {
	out := make([]spec.Fleet, 0, len(got.Fleets))
	for _, f := range got.Fleets {
		out = append(out, spec.Fleet{Name: f.Name, File: f.File, Env: f.Env})
	}
	return out
}

// sameFleets is whether a and b list the same fleets, in order.
func sameFleets(a, b []spec.Fleet) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Same(b[i]) {
			return false
		}
	}
	return true
}
