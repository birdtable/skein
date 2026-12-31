//go:build cgo

package upkeep

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Restore puts backup, which must be one of the fleet name's own, in the
// place of its closed database, with the gap in its ledger and every agent
// the replaced one kept from starting still so. The name "" is the machine's
// database, which holds neither.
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
	return store.RestoreFleet(ctx, store.FleetRestore{Project: name, Machine: d.Host, Backup: backup, Path: path, At: time.Now()}, func(held []spec.StopHold, unread error) ([]byte, error) {
		return d.gapLine(name, found[i].At, held, unread)
	})
}

// gapLine is the line of this machine's chain that says project was restored
// from a backup taken at taken, and which agents the replaced database held
// down, held here too, or why that is unread.
func (d Databases) gapLine(project string, taken time.Time, held []spec.StopHold, unread error) ([]byte, error) {
	reason := "restored from the backup of " + taken.UTC().Format(time.RFC3339) + ": what was written since is not in this record"
	switch {
	case unread != nil:
		reason += fmt.Sprintf("; the agents stopped since are unread, so one of them may start again: %v", unread)
	case len(held) > 0:
		agents := make([]string, len(held))
		for i, h := range held {
			agents[i] = h.Agent
		}
		reason += "; still kept from starting, as in the replaced database: " + strings.Join(agents, ", ")
	}
	return json.Marshal(ledger.Line{Machine: d.Host, At: time.Now().UTC(), Project: project, Action: ledger.Gap, By: cmp.Or(d.By, "engine"), Reason: reason})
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
