//go:build cgo

package upkeep

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
)

// Restore puts backup, which must be one of the fleet name's own, in the
// place of its closed database, and writes the gap in its ledger. The name ""
// is the machine's database, which holds no ledger.
func (d Databases) Restore(ctx context.Context, name, backup string) (string, error) {
	if name == "" {
		return d.restoreMachine(ctx, backup)
	}
	found, err := store.Backups(filepath.Dir(backup), "fleet-"+name)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(found, func(f store.BackupFile) bool { return f.Path == backup })
	if i < 0 {
		return "", fmt.Errorf("%s is no backup of the fleet %s", backup, name)
	}
	path, err := d.Dirs.FleetDatabase(name)
	if err != nil {
		return "", err
	}
	kept, err := store.Restore(ctx, backup, path, time.Now())
	if err != nil {
		return kept, err
	}
	// Whoever asked may have gone, and the line is still owed.
	if err := d.writeGap(context.WithoutCancel(ctx), path, name, found[i].At); err != nil {
		return kept, fmt.Errorf("restored, the replaced database kept at %s, but its history has no line for the gap: %w", kept, err)
	}
	return kept, nil
}

// writeGap adds to the ledger of the closed database at path, restored from a
// backup taken at taken, one line on this machine's chain that says so.
func (d Databases) writeGap(ctx context.Context, path, project string, taken time.Time) (err error) {
	db, err := store.OpenWriter(ctx, path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	b, err := json.Marshal(ledger.Line{Machine: d.Host, At: time.Now().UTC(), Project: project, Action: ledger.Gap, By: cmp.Or(d.By, "engine"),
		Reason: "restored from the backup of " + taken.UTC().Format(time.RFC3339) + ": what was written since is not in this record"})
	if err != nil {
		return err
	}
	return db.RecordLine(ctx, project, b)
}

// restoreMachine is Restore of the machine's database.
func (d Databases) restoreMachine(ctx context.Context, backup string) (string, error) {
	found, err := store.Backups(filepath.Dir(backup), "machine")
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(found, func(f store.BackupFile) bool { return f.Path == backup }) {
		return "", fmt.Errorf("%s is no backup of the machine's database", backup)
	}
	path, err := d.Dirs.MachineDatabase()
	if err != nil {
		return "", err
	}
	return store.Restore(ctx, backup, path, time.Now())
}
