package cmd

// data restore: restore that asks. It names the backup, its age and what was
// written after it, and goes on once the backup's name is typed.

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/app/ledgercheck"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// restorePlan is data restore's --json: the backup, and how many ledger lines
// came after it, or why they can't be counted.
type restorePlan struct {
	Database   string    `json:"database"`
	Backup     string    `json:"backup"`
	Taken      time.Time `json:"taken"`
	LinesSince *int      `json:"linesSince,omitempty"`
	Unread     string    `json:"unread,omitempty"`
}

// dataRestore restores t from a backup in folder, a person's to ask for:
// Restore has refused an agent. The plan is read from the Engine, which is
// started where it is stopped.
func dataRestore(ctx context.Context, d paths.Dirs, t restoreTarget, folder string, o RestoreOptions) int {
	if o.JSON && o.Yes {
		return jsonActs("--yes")
	}
	if code := wakeForPast(ctx, d, "to read the backups", o.JSON); code != 0 {
		return code
	}
	found, err := ledgercheck.Named(ctx, EngineBackups(d.State), t.database, t.of, folder, o.Backup)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	since := linesSince(ctx, d, t, found)
	if o.JSON {
		p := restorePlan{Database: t.database, Backup: found.Path, Taken: found.Taken, Unread: since.why}
		if since.why == "" {
			p.LinesSince = &since.lines
		}
		return printJSON(p)
	}
	sayRestore(t, found, since)
	if code, yes := askRestore(o, t, found, since); !yes {
		return code
	}
	con.SetDryRun(false)
	return restored(ctx, d, t, found.Path)
}

// askRestore asks for found's name, typed in full, before it replaces t, and
// is whether the restore goes on, or else what the command ends on. --yes
// answers in advance, and for a backup something was, or may have been,
// written after, only beside its exact name in --backup.
func askRestore(o RestoreOptions, t restoreTarget, found spec.DatabaseBackup, since written) (int, bool) {
	name, more, fallback := filepath.Base(found.Path), "", "{data} {restore}"
	if o.Backup == "" {
		more = " --backup " + name
	}
	if o.Machine {
		fallback += " --machine-db"
	}
	line := yesLine(fallback, more)
	switch {
	case o.Preview:
		return ui.End(ui.Done("nothing restored")), false
	case o.Yes && o.Backup == "" && (since.lines > 0 || since.why != ""):
		return ending.As(ending.Refused, ui.End(ui.Refused("the backup is older than "+t.of+", so --yes takes it only by its name: "+line))), false
	case o.Yes:
		return 0, true
	case !CanAsk():
		return needsYes("a restore", line), false
	}
	yes, unasked := con.ConfirmName("put it in the place of "+t.of, name, "--backup "+name+" --yes")
	switch {
	case unasked != nil:
		return needsYes("a restore", line), false
	case !yes:
		return ui.End(ui.Done("nothing restored")), false
	}
	return 0, true
}
