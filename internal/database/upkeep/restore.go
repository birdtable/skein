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
	return store.RestoreFleet(ctx, store.FleetRestore{Project: name, Machine: d.Host, Backup: backup, Path: path, At: time.Now()}, func(done store.Restored) ([]byte, error) {
		return d.gapLine(name, found[i].At, done)
	})
}

// gapLine is the line of this machine's chain that says project was restored
// from a backup taken at taken: which agents the replaced database kept from
// starting, kept so here too, or why that is unread, and what the backup
// still had to do and which of its notes no agent is given, set aside.
func (d Databases) gapLine(project string, taken time.Time, done store.Restored) ([]byte, error) {
	reason := "restored from the backup of " + taken.UTC().Format(time.RFC3339) + ": what was written since is not in this record"
	switch {
	case done.Unread != nil:
		reason += fmt.Sprintf("; the agents stopped since are unread, so one of them may start again: %v", done.Unread)
	case len(done.Held) > 0:
		agents := make([]string, len(done.Held))
		for i, h := range done.Held {
			agents[i] = h.Agent
		}
		reason += "; still kept from starting, as in the replaced database: " + strings.Join(agents, ", ")
	}
	if len(done.Aside) > 0 {
		work := make([]string, len(done.Aside))
		for i, q := range done.Aside {
			work[i] = fmt.Sprintf("%s %s (queued %s)", q.Action, q.Agent, q.CreatedAt.UTC().Format(time.RFC3339))
		}
		reason += "; queued in the backup and set aside, not done: " + strings.Join(work, ", ")
	}
	if done.NotesUnread != nil && done.Unread == nil {
		reason += fmt.Sprintf("; the notes sent and taken since are unread: %v", done.NotesUnread)
	}
	if len(done.Notes) > 0 {
		notes := make([]string, len(done.Notes))
		for i, n := range done.Notes {
			notes[i] = fmt.Sprintf("%s to %s from %s (sent %s)", n.ID, n.Agent, n.From, n.At.UTC().Format(time.RFC3339))
		}
		reason += "; notes in the backup, not delivered since they may have been by now: " + strings.Join(notes, ", ")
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
