package upkeep

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Order does what m, a message of spec.DatabaseUpkeep, orders for the
// database name, "machine" or "fleet-<name>", and answers it. db is that
// database, opened only by an order that needs it open: the newest backup and
// a restore are most wanted of a database that does not open.
func (k *Keeper) Order(ctx context.Context, name string, db spec.OrderedDatabase, m spec.DatabaseMessage) spec.DatabaseAnswer {
	got, err := k.order(ctx, name, db, m)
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

func (k *Keeper) order(ctx context.Context, name string, db spec.OrderedDatabase, m spec.DatabaseMessage) (any, error) {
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
		open, err := db.Open(ctx)
		if err != nil {
			return nil, err
		}
		return k.Backup(ctx, only{Name: name, DB: open}, folder, keep)[0], nil
	case "LastBackup":
		return k.lastOf(name, m)
	case "Compact":
		if err := arguments(m); err != nil {
			return nil, err
		}
		open, err := db.Open(ctx)
		if err != nil {
			return nil, err
		}
		fleet, ok := strings.CutPrefix(name, "fleet-")
		if !ok {
			fleet = machineKey
		}
		return k.compact(ctx, k.Compact, fleet, open)
	case "Check":
		return checked(ctx, name, db, m)
	case "Export":
		return k.export(ctx, name, db, m)
	case "Restore":
		return k.restore(ctx, name, db, m)
	case "StepBack":
		return steppedBack(ctx, name, db, m)
	}
	return nil, fmt.Errorf("%s: this skein-database does no such upkeep yet", m.Name)
}

// checked is what a check of the database name read.
func checked(ctx context.Context, name string, db spec.OrderedDatabase, m spec.DatabaseMessage) (any, error) {
	if err := arguments(m); err != nil {
		return nil, err
	}
	open, err := db.Open(ctx)
	if err != nil {
		return nil, err
	}
	c, ok := open.(spec.Checker)
	if !ok {
		return nil, fmt.Errorf("%s's database is of a kind that is not checked", name)
	}
	return c.Check(ctx)
}

// steppedBack sets the database name back to the layout of the release m
// names, and is that layout's version. The database stays open as it is: this
// program's next open of it would step it again.
func steppedBack(ctx context.Context, name string, db spec.OrderedDatabase, m spec.DatabaseMessage) (any, error) {
	var release string
	if err := arguments(m, &release); err != nil {
		return nil, err
	}
	layout, err := spec.DatabaseLayoutOf(release)
	if err != nil {
		return nil, err
	}
	open, err := db.Open(ctx)
	if err != nil {
		return nil, err
	}
	b, ok := open.(spec.StepsBack)
	if !ok {
		return nil, fmt.Errorf("%s's database is of a kind that is not set back", name)
	}
	return layout.Of(name), b.StepBack(ctx, layout.Of(name))
}

// An asIs reads a database that does not open.
type asIs interface {
	AsItIs(ctx context.Context, name string) (io.Closer, error)
}

// export is a fleet's database exported to the folder m names. One that does
// not open is read as it is.
func (k *Keeper) export(ctx context.Context, name string, db spec.OrderedDatabase, m spec.DatabaseMessage) (any, error) {
	var folder string
	if err := arguments(m, &folder); err != nil {
		return nil, err
	}
	fleet, ok := strings.CutPrefix(name, "fleet-")
	if !ok {
		return nil, errors.New("the machine's database is not exported: only a fleet's is")
	}
	open, err := db.Open(ctx)
	if err == nil {
		return k.Export(ctx, open, fleet, folder)
	}
	disk, ok := k.Disk.(asIs)
	if !ok {
		return nil, err
	}
	read, rerr := disk.AsItIs(ctx, name)
	if rerr != nil {
		return nil, errors.Join(err, rerr)
	}
	defer read.Close() //nolint:errcheck // nothing was written to it
	return k.Export(ctx, read, fleet, folder)
}

// restore puts the backup m names in the database name's place, and answers
// where the one it replaced is kept. A fleet's ledger says it, and k.Say the
// machine's, whose database holds none.
func (k *Keeper) restore(ctx context.Context, name string, db spec.OrderedDatabase, m spec.DatabaseMessage) (any, error) {
	var backup, kept string
	if err := arguments(m, &backup); err != nil {
		return nil, err
	}
	if err := wholePath(backup); err != nil {
		return nil, err
	}
	fleet, _ := strings.CutPrefix(name, "fleet-")
	if name == spec.MachineDatabaseName {
		fleet = machineKey
	}
	var failed error
	err := db.Replace(ctx, func(ctx context.Context) (bool, error) {
		kept, failed = k.Restore(ctx, fleet, backup)
		// A restore that failed with nothing kept moved nothing, so nobody has
		// anything of this database to forget.
		return failed == nil || kept != "", failed
	})
	if failed == nil && err != nil && kept != "" { // restored, and then not opened
		err = fmt.Errorf("restored, the replaced database kept at %s: %w", kept, err)
	}
	if fleet == machineKey && err == nil {
		k.say("the machine's database is restored from %s, the replaced one kept at %s", backup, cmp.Or(kept, "no place: there was none"))
	}
	return kept, err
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

// wholePath refuses a path that would be read against skein-database's own
// folder.
func wholePath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("a backup and its folder are named by their whole path, and this is not one: " + path)
	}
	return nil
}

// only is one database, held open by whoever ordered its upkeep.
type only spec.HeldDatabase

func (o only) Held() []spec.HeldDatabase { return []spec.HeldDatabase{spec.HeldDatabase(o)} }

func (o only) WhileOpen(do func([]spec.HeldDatabase)) { do(o.Held()) }
