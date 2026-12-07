package process

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// A Restorer puts the backup file in the place of the closed database of the
// fleet name, and answers where the replaced one is kept. A Databases that is
// no Restorer restores none.
type Restorer interface {
	Restore(ctx context.Context, name, backup string) (string, error)
}

// Restore puts backup in the place of the owned fleet name's database: it is
// closed, restored and opened again, the fleet owned throughout, and no
// backup or export reads it meanwhile. A restore that fails opens the
// database again as it was. One that then does not open leaves the fleet not
// owned, still on the list for the next start.
func (f *Fleets) Restore(ctx context.Context, name, backup string) (string, error) {
	f.copying.Lock()
	defer f.copying.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.owned[name]; !ok {
		return "", fmt.Errorf("%q is %w by this engine", name, door.ErrNotOwned)
	}
	r, ok := f.copier.(Restorer)
	if !ok || f.open == nil {
		return "", errors.New("this engine restores no database")
	}
	var kept string
	err := f.closeOne(name)
	if err != nil {
		err = fmt.Errorf("%s's database did not close, so nothing is restored: %w", name, err)
	} else {
		kept, err = r.Restore(ctx, name, backup)
	}
	db, oerr := f.open(name)
	if oerr != nil {
		delete(f.owned, name)
		delete(f.env, name)
		return kept, errors.Join(err, fmt.Errorf("%s's database does not open, so this engine no longer owns it: %w", name, oerr))
	}
	f.dbs[name] = db
	return kept, err
}
