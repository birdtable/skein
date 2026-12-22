package cmd

// backup: the machine's database and each owned fleet's, written by
// skein-engine, which alone has them open, into a folder. A dry run until
// --apply (R1), naming each database and where it goes.

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineBackups is the backup of the databases of the engine whose state
// folder is state, as cmd/skein wires it; nil asks no engine.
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

// Backup plans a backup of every database skein-engine holds, and with
// --apply has the engine make it.
func Backup(ctx context.Context, d paths.Dirs, o BackupOptions) int {
	if o.JSON && !con.DryRun() {
		return jsonActs("--apply")
	}
	folder, keep, code := backupTo(d, "--to", o)
	if code != 0 {
		return code
	}
	if EngineBackups == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("no skein-engine is reached from here, so nothing is backed up"))
	}
	engine := EngineBackups(d.State)
	if !o.JSON {
		engine = woke(ctx, d, "", "nothing is backed up", engine)
	}
	held, err := engine.Held(ctx)
	if errors.Is(err, spec.ErrEngineDown) {
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("skein-engine does not answer, and its databases are open to it alone, so nothing is backed up: %v", err)))
	}
	if err != nil {
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("what skein-engine holds could not be read: %v", err)))
	}
	if o.JSON {
		return printJSON(backupPlan{To: folder, Keep: keep, Databases: databasesOf(held)})
	}
	con.Change("copy the machine's database into %s", ui.Name(folder))
	for _, f := range held.Fleets {
		con.Change("copy %s's database into %s", f.Name, ui.Name(folder))
	}
	con.Info("%s", con.Note("the newest "+strconv.Itoa(keep)+" of each database are kept there; a fleet the Engine does not own is not backed up"))
	if con.DryRun() {
		line := names.Expand(names.Tool+" {backup} --apply --to ") + strconv.Quote(folder) + " --keep " + strconv.Itoa(keep)
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(line)))
	}
	made, err := engine.Backup(ctx, folder, keep)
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
