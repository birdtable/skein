package process

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Restorer puts the backup file in the place of the closed database of the
// fleet name, "" for the machine's, and answers where the replaced one is
// kept. A Databases that is no Restorer restores none.
type Restorer interface {
	Restore(ctx context.Context, name, backup string) (string, error)
}

// Restore puts backup in the place of the owned fleet name's database: it is
// closed, restored and opened again, the fleet owned throughout, and no
// backup or export reads it meanwhile. A restore that fails opens the
// database again as it was. One that then does not open leaves the fleet not
// owned, still on the list for the next start. The name "" is the machine's
// database (restoreMachine).
func (f *Fleets) Restore(ctx context.Context, name, backup string) (string, error) {
	defer f.listMoved() // once both locks are free: the list, or who is owned, may be another
	f.copying.Lock()
	defer f.copying.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == "" {
		return f.restoreMachine(ctx, backup)
	}
	if _, ok := f.owned[name]; !ok {
		return "", fmt.Errorf("%q is %w by this engine", name, door.ErrNotOwned)
	}
	r, ok := f.copier.(Restorer)
	if !ok || f.open == nil {
		return "", errors.New("this engine restores no database")
	}
	var kept string
	err := f.shut(name)                    // with f.mu free: a close that hangs keeps no other database open
	if errors.Is(err, spec.ErrNotClosed) { // the file may still be held: not replaced, nor opened until the close returns
		return "", fmt.Errorf("%s's database did not close, so nothing is restored: %w", name, err)
	}
	if err != nil {
		err = fmt.Errorf("%s's database did not close, so nothing is restored: %w", name, err)
	} else {
		kept, err = r.Restore(ctx, name, backup)
	}
	_, oerr := f.openOne(name)
	if oerr != nil {
		delete(f.owned, name)
		delete(f.env, name)
		return kept, errors.Join(err, fmt.Errorf("%s's database does not open, so this engine no longer owns it: %w", name, oerr))
	}
	return kept, err
}

// restoreMachine is Restore of the machine's database, under both locks. One
// that does not open afterwards leaves the engine with none, so it counts no
// send until it starts again.
func (f *Fleets) restoreMachine(ctx context.Context, backup string) (string, error) {
	r, ok := f.copier.(Restorer)
	if !ok || f.openMachine == nil {
		return "", errors.New("this engine restores no database")
	}
	var kept string
	err := f.closeMachine()
	if errors.Is(err, spec.ErrNotClosed) {
		return "", fmt.Errorf("the machine's database did not close, so nothing is restored, and no send is counted until the engine starts again: %w", err)
	}
	if err != nil {
		err = fmt.Errorf("the machine's database did not close, so nothing is restored: %w", err)
	} else {
		kept, err = r.Restore(ctx, "", backup)
	}
	m, oerr := f.openMachine()
	if oerr != nil {
		return kept, errors.Join(err, fmt.Errorf("the machine's database does not open, so no send is counted until the engine starts again: %w", oerr))
	}
	f.machine, f.sends = m, m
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
