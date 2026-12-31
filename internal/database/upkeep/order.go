package upkeep

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Order does what m, a message of spec.DatabaseUpkeep, orders for the
// database name, "machine" or "fleet-<name>", and answers it. open opens that
// database, and is called only by an order that needs it open: the newest
// backup is most wanted of a database that does not open. Whoever hands it
// open closes no database while Order runs.
func (k *Keeper) Order(ctx context.Context, name string, open func(context.Context) (io.Closer, error), m spec.DatabaseMessage) spec.DatabaseAnswer {
	got, err := k.order(ctx, name, open, m)
	if err != nil {
		return spec.DatabaseAnswer{Refused: spec.RefusalOf(err)}
	}
	raw, err := spec.WriteDatabaseValue(got)
	if err != nil {
		return spec.DatabaseAnswer{Refused: spec.RefusalOf(fmt.Errorf("%s: the answer can't be written: %w", m.Name, err))}
	}
	a := spec.DatabaseAnswer{}
	a.Results = append(a.Results, raw)
	return a
}

func (k *Keeper) order(ctx context.Context, name string, open func(context.Context) (io.Closer, error), m spec.DatabaseMessage) (any, error) {
	switch m.Name {
	case "Backup":
		var folder string
		var keep int
		if err := arguments(m, &folder, &keep); err != nil {
			return nil, err
		}
		if err := wholePath(folder); err != nil {
			return nil, err
		}
		if keep < 1 {
			return nil, fmt.Errorf("a backup keeps at least 1 file, not %d", keep)
		}
		db, err := open(ctx)
		if err != nil {
			return nil, err
		}
		return k.Backup(ctx, only{Name: name, DB: db}, folder, keep)[0], nil
	case "LastBackup":
		return k.lastOf(name, m)
	case "Compact":
		if err := arguments(m); err != nil {
			return nil, err
		}
		db, err := open(ctx)
		if err != nil {
			return nil, err
		}
		fleet, ok := strings.CutPrefix(name, "fleet-")
		if !ok {
			fleet = machineKey
		}
		return k.compact(ctx, k.Compact, fleet, db)
	}
	return nil, fmt.Errorf("%s: this skein-database does no such upkeep yet", m.Name)
}

// lastOf is the newest backup of the database name in the folder m names.
func (k *Keeper) lastOf(name string, m spec.DatabaseMessage) (any, error) {
	var folder string
	if err := arguments(m, &folder); err != nil {
		return nil, err
	}
	if err := wholePath(folder); err != nil {
		return nil, err
	}
	if k.Disk == nil { // nothing is opened here, so no open refuses first
		return nil, errors.New("this skein-database was built with no database in it, and can't tell the newest backup")
	}
	return k.Last(only{Name: name}, folder)[0], nil
}

// arguments reads m's arguments into into, one each.
func arguments(m spec.DatabaseMessage, into ...any) error {
	if len(m.Args) != len(into) {
		return fmt.Errorf("%s takes %d arguments, and was given %d", m.Name, len(into), len(m.Args))
	}
	for i, v := range into {
		if err := spec.ReadDatabaseValue(m.Args[i], v); err != nil {
			return fmt.Errorf("%s: an argument can't be read: %w", m.Name, err)
		}
	}
	return nil
}

// wholePath refuses a folder that would be read against skein-database's own.
func wholePath(folder string) error {
	if !filepath.IsAbs(folder) || filepath.Clean(folder) != folder {
		return errors.New("a backup's folder is named by its whole path, and this is not one: " + folder)
	}
	return nil
}

// only is one database, held open by whoever ordered its upkeep.
type only spec.HeldDatabase

func (o only) Held() []spec.HeldDatabase { return []spec.HeldDatabase{spec.HeldDatabase(o)} }

func (o only) WhileOpen(do func([]spec.HeldDatabase)) { do(o.Held()) }
