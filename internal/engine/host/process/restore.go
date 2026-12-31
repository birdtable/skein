package process

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// Restore has skein-database put backup in the place of the owned fleet name's
// database, or the machine's for "", and answers where the one before is kept.
// The fleet stays owned. What the engine kept of the one before is dropped
// before the caller is answered: the stream says it too, and may say it later.
func (f *Fleets) Restore(ctx context.Context, name, backup string) (string, error) {
	f.mu.Lock()
	_, owned := f.owned[name]
	f.mu.Unlock()
	if name != "" && !owned {
		return "", fmt.Errorf("%q is %w by this engine", name, door.ErrNotOwned)
	}
	if f.upkeep == nil {
		return "", errors.New("this engine restores no database")
	}
	kept, err := f.upkeep.Restore(ctx, name, backup)
	if err == nil || kept != "" { // kept, the one before is out of its place whatever failed next
		f.replaced(name, false)
	}
	if err == nil && name != "" {
		f.timersMoved()
	}
	return kept, err
}

// closeMachine closes the machine's database, where one is open.
func (f *Fleets) closeMachine() error {
	m := f.machine
	if m == nil {
		return nil
	}
	f.machine, f.sends = nil, nil
	return f.ends.close("", m)
}
