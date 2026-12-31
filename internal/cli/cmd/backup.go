package cmd

// backup: the machine's database and each fleet's on this machine, written by
// skein-database, which alone has them open, into a folder. --dry-run names
// each database and where it goes, from the files alone (R1). Only a person
// has one made.

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineBackups is the backup of the databases of state, a state folder, as
// cmd/skein wires it; nil asks nothing.
var EngineBackups func(state string) spec.EngineBackups //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// BackupOptions are backup's arguments: To is the folder, "" for
// machine.toml's [backup] to, and Keep how many of each database are kept,
// 0 for its keep. JSON is the plan in its machine-readable form.
type BackupOptions struct {
	To   string
	Keep int
	JSON bool
}

// backupPlan is backup's --json: the databases a backup copies, and where.
type backupPlan struct {
	To        string   `json:"to"`
	Keep      int      `json:"keep"`
	Databases []string `json:"databases"`
}

// Backup has skein-database back up every database on this machine, and under
// --dry-run plans it.
func Backup(ctx context.Context, d paths.Dirs, o BackupOptions) int {
	if o.JSON && !con.DryRun() {
		return jsonActs("add --dry-run")
	}
	if !con.DryRun() {
		if code := refuseFlagForAgent(ctx, "a backup"); code != 0 {
			return code
		}
	}
	folder, keep, code := backupTo(d, "--to", o)
	if code != 0 {
		return code
	}
	if EngineBackups == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("%v, so nothing is backed up", errNoDatabaseHere))
	}
	databases := EngineBackups(d.State)
	held, err := databases.Held(ctx)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("which databases are on this machine could not be read, so nothing is backed up: %v", err))
	}
	if o.JSON {
		return printJSON(backupPlan{To: folder, Keep: keep, Databases: databasesOf(held)})
	}
	con.Change("copy the machine's database into %s", ui.Name(folder))
	for _, f := range held.Fleets {
		con.Change("copy %s's database into %s", f.Name, ui.Name(folder))
	}
	con.Info("%s", con.Note("the newest "+strconv.Itoa(keep)+" of each database are kept there"))
	if con.DryRun() {
		return dryRan("nothing written")
	}
	if code := wakeDatabase(ctx, d, "to back the databases up", false); code != 0 {
		return code
	}
	made, err := databases.Backup(ctx, folder, keep)
	if errors.Is(err, spec.ErrDatabaseDown) {
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("%s does not answer, so nothing is backed up: %v", spec.DatabaseProgram, err)))
	}
	if err != nil {
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("the backup was not made: %v", err)))
	}
	return saidBackups(made)
}

// backupTo is the backups' folder, absolute, and how many of each database
// are kept: o's, or else machine.toml's [backup]. flag names o.To.
func backupTo(d paths.Dirs, flag string, o BackupOptions) (folder string, keep, code int) {
	mc, err := thisMachineConfig(d)
	if err != nil {
		return "", 0, ending.As(ending.Failed, ui.Die("machine.toml could not be read: %v", err))
	}
	folder, keep = o.To, o.Keep
	if keep == 0 {
		keep = mc.BackupKeep()
	}
	if keep < 1 {
		return "", 0, ending.As(ending.Usage, ui.Die("--keep is %d, and 1 or more are kept", keep))
	}
	if folder == "" && mc.Backup.To != "" {
		if folder, err = d.Expand(mc.Backup.To); err != nil {
			return "", 0, ending.As(ending.Failed, ui.Die("[backup] to can't be read: %v", err))
		}
	}
	if folder == "" {
		return "", 0, ending.As(ending.Usage, ui.Die("no backup is set: give %s <folder>, or set [backup] to in machine.toml", flag))
	}
	if folder, err = filepath.Abs(folder); err != nil {
		return "", 0, ending.As(ending.Failed, ui.Die("the folder %s can't be read: %v", folder, err))
	}
	return folder, keep, 0
}

// saidBackups says each database's backup, or why it has none, and fails
// where any has none.
func saidBackups(made []spec.DatabaseBackup) int {
	failed := 0
	for _, b := range made {
		if b.Error != "" {
			failed++
			con.Info("%s", con.Attn(b.Database+" was not backed up whole: "+b.Error))
			continue
		}
		con.Info("%s  %s", b.Database, ui.Name(b.Path))
	}
	if failed > 0 {
		return ending.As(ending.Failed, ui.Die("%d of %d databases were not backed up whole", failed, len(made)))
	}
	return ui.End(ui.Done("backed up " + strconv.Itoa(len(made)) + " databases"))
}
