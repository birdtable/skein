package main

import (
	"context"
	"io"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ process.Upkeep = clientUpkeep{}

// clientUpkeep is the care of the Engine's databases, which skein-database
// does: the Engine asks for what a person's command ordered of it, and says
// whose settings are written.
type clientUpkeep struct{ c *clients }

// of asks upkeep of the database name; upkeep passes no queue, since an order
// is never sent twice.
func (u clientUpkeep) of(name string) *databaseclient.Client {
	return databaseclient.New(u.c.reads.To(name), "")
}

func (u clientUpkeep) databases() databaseclient.Databases {
	return databaseclient.Databases{Dirs: u.c.dirs, Program: u.c.reads}
}

// Settled goes over the granted connection.
func (u clientUpkeep) Settled(ctx context.Context, databases []string) error {
	return u.c.writes.Settled(ctx, databases)
}

func (u clientUpkeep) Backup(ctx context.Context, held spec.HeldDatabases, folder string, keep int) []spec.DatabaseBackup {
	return u.each(held, func(c *databaseclient.Client) (spec.DatabaseBackup, error) { return c.Backup(ctx, folder, keep) })
}

func (u clientUpkeep) Last(held spec.HeldDatabases, folder string) []spec.DatabaseBackup {
	ctx, cancel := context.WithTimeout(u.c.ctx, shownWait)
	defer cancel()
	return u.each(held, func(c *databaseclient.Client) (spec.DatabaseBackup, error) { return c.LastBackup(ctx, folder) })
}

// each asks each held database in turn; one that fails says why in its entry.
func (u clientUpkeep) each(held spec.HeldDatabases, ask func(*databaseclient.Client) (spec.DatabaseBackup, error)) []spec.DatabaseBackup {
	var all []spec.DatabaseBackup
	for _, h := range held.Held() {
		b, err := ask(u.of(h.Name))
		b.Database = h.Name
		if err != nil {
			b.Error = err.Error()
		}
		all = append(all, b)
	}
	return all
}

func (u clientUpkeep) Restore(ctx context.Context, fleet, backup string) (string, error) {
	return u.databases().Restore(ctx, fleet, backup)
}

func (u clientUpkeep) Export(ctx context.Context, _ io.Closer, fleet, name string) (spec.EngineExported, error) {
	return u.databases().Export(ctx, fleet, name)
}

// Footprints is what each database skein-database has open takes. Where it does
// not say, each the Engine uses is there unread, never 0.
func (u clientUpkeep) Footprints(ctx context.Context, held spec.HeldDatabases) []spec.EngineDatabase {
	all, err := u.c.reads.Footprints(ctx)
	if err == nil {
		return all
	}
	all = nil
	for _, h := range held.Held() {
		all = append(all, spec.EngineDatabase{Name: h.Name, Unread: []string{err.Error()}})
	}
	return all
}
