package databaseclient

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/folder"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const fleetPrefix = "fleet-"

var (
	_ spec.EngineBackups      = Databases{}
	_ spec.EngineRestores     = Databases{}
	_ spec.EngineExports      = Databases{}
	_ spec.EngineLedger       = Databases{}
	_ spec.EnginePicker       = Databases{}
	_ spec.DatabaseSizeReader = Databases{}
)

// Databases are the databases of one state folder as a command asks after
// them, with an Engine or none. A program that does not answer is
// spec.ErrDatabaseDown. No call leaves a connection open: the app asks for as
// long as it is up, and an open one keeps the program from its rest.
type Databases struct {
	Dirs paths.Dirs
}

// Held is every fleet with a database on disk, by name. It asks the program
// nothing, so a plan can be made while none runs.
func (d Databases) Held(context.Context) (spec.EngineFleets, error) {
	var out spec.EngineFleets
	names, err := folder.Databases(d.Dirs)
	for _, name := range names {
		if fleet, ok := strings.CutPrefix(name, fleetPrefix); ok {
			out.Fleets = append(out.Fleets, spec.EngineFleet{Name: fleet})
		}
	}
	return out, err
}

// Backup backs each database up into folder, the machine's first.
func (d Databases) Backup(ctx context.Context, folder string, keep int) ([]spec.DatabaseBackup, error) {
	return d.each(ctx, func(c *Client) (spec.DatabaseBackup, error) { return c.Backup(ctx, folder, keep) })
}

// Last is each database's newest backup in folder, of one that does not open
// too.
func (d Databases) Last(ctx context.Context, folder string) ([]spec.DatabaseBackup, error) {
	return d.each(ctx, func(c *Client) (spec.DatabaseBackup, error) { return c.LastBackup(ctx, folder) })
}

// each asks every database in turn, the machine's first. What one answers
// with an error is its entry's, and the others are asked all the same; a
// program that never answered is the error of them all.
func (d Databases) each(ctx context.Context, ask func(*Client) (spec.DatabaseBackup, error)) ([]spec.DatabaseBackup, error) {
	held, err := d.Held(ctx)
	if err != nil {
		return nil, err
	}
	p := At(d.Dirs.State)
	defer p.Close()
	var out []spec.DatabaseBackup
	for _, fleet := range slices.Insert(held.Fleets, 0, spec.EngineFleet{}) {
		name := databaseOf(fleet.Name)
		b, err := ask(of(p, name))
		switch {
		case err != nil && ctx.Err() != nil, errors.Is(err, ErrNoAnswer) && len(out) == 0:
			return out, err
		case err != nil:
			b = spec.DatabaseBackup{Database: name, Error: err.Error()}
		}
		out = append(out, b)
	}
	return out, nil
}

// Restore puts backup in the place of the fleet name's database, the
// machine's where name is "".
func (d Databases) Restore(ctx context.Context, name, backup string) (kept string, err error) {
	p := At(d.Dirs.State)
	defer p.Close()
	return of(p, databaseOf(name)).Restore(ctx, backup)
}

// Export is spec.EngineExports'.
func (d Databases) Export(ctx context.Context, fleet, name string) (spec.EngineExported, error) {
	p := At(d.Dirs.State)
	defer p.Close()
	return of(p, databaseOf(fleet)).Export(ctx, name)
}

// Ledger is spec.EngineLedger's.
func (d Databases) Ledger(ctx context.Context, project, machine string, w io.Writer) error {
	return d.ledger(project, func(c *Client) error { return c.LedgerLines(ctx, machine, w) })
}

// LedgerAfter is spec.EngineLedger's.
func (d Databases) LedgerAfter(ctx context.Context, project, machine string, after uint64, w io.Writer) error {
	return d.ledger(project, func(c *Client) error { return c.LedgerAfter(ctx, machine, after, w) })
}

// LedgerPicked is spec.EnginePicker's.
func (d Databases) LedgerPicked(ctx context.Context, project, machine string, pick spec.LedgerPick, w io.Writer) error {
	return d.ledger(project, func(c *Client) error { return c.LedgerPicked(ctx, machine, pick, w) })
}

// ledger reads project's, which has no line where it has no database.
func (d Databases) ledger(project string, read func(*Client) error) error {
	path, err := d.Dirs.FleetDatabase(project)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	p := At(d.Dirs.State)
	defer p.Close()
	return read(of(p, databaseOf(project)))
}

// DatabaseSizes is spec.DatabaseSizeReader's.
func (d Databases) DatabaseSizes(ctx context.Context, machine string, since time.Time) ([]spec.DatabaseSize, error) {
	p := At(d.Dirs.State)
	defer p.Close()
	return of(p, spec.MachineDatabaseName).DatabaseSizes(ctx, machine, since)
}

// of asks and orders alone, and only a write is told apart by its run.
func of(p *Program, database string) *Client { return New(p.To(database), "") }

// databaseOf is what fleet's database is called, the machine's for "".
func databaseOf(fleet string) string {
	if fleet == "" {
		return spec.MachineDatabaseName
	}
	return fleetPrefix + fleet
}
