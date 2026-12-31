package databaseclient

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Backup is the message of its name: a backup of the database into folder,
// which keeps the newest keep of them.
func (c *Client) Backup(ctx context.Context, folder string, keep int) (spec.DatabaseBackup, error) {
	return one[spec.DatabaseBackup](ctx, c, "Backup", folder, keep)
}

// LastBackup is the message of its name, answered of a database that does not
// open too.
func (c *Client) LastBackup(ctx context.Context, folder string) (spec.DatabaseBackup, error) {
	return one[spec.DatabaseBackup](ctx, c, "LastBackup", folder)
}

// Compact is the message of its name.
func (c *Client) Compact(ctx context.Context) (spec.Compacted, error) {
	return one[spec.Compacted](ctx, c, "Compact")
}

// Export is the message of its name, which a fleet's database alone answers.
func (c *Client) Export(ctx context.Context, name string) (spec.EngineExported, error) {
	return one[spec.EngineExported](ctx, c, "Export", name)
}

// Restore is the message of its name: backup in the database's place, and
// where the one it replaced is kept, "" for none.
func (c *Client) Restore(ctx context.Context, backup string) (kept string, err error) {
	return one[string](ctx, c, "Restore", backup)
}

// Check is the message of its name.
func (c *Client) Check(ctx context.Context) (spec.DatabaseChecked, error) {
	return one[spec.DatabaseChecked](ctx, c, "Check")
}

// StepBack is the message of its name: the database set back to release's
// layout, every row kept, and the version it then holds.
func (c *Client) StepBack(ctx context.Context, release string) (version int, err error) {
	return one[int](ctx, c, "StepBack", release)
}
