package cmd

// restore: the fleet's database put back from its newest backup, by
// skein-engine, which alone has it open. A dry run until --apply (R1),
// naming the backup, its age and what was written since. Only a person
// applies it: the lines written since leave the record.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/ledgercheck"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineRestores is the restore of a fleet's database by the engine whose
// state folder is state, as cmd/skein wires it; nil asks no engine.
var EngineRestores func(state string) spec.EngineRestores //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// RestoreOptions are restore's arguments: File is the roster, From the
// folder of the backups, "" for machine.toml's [backup] to, and Backup the
// one the plan named, "" for whichever is newest.
type RestoreOptions struct {
	File   string
	From   string
	Backup string
}

// Restore plans the restore of the fleet's database from its newest backup,
// and with --apply has the engine make it, then checks the ledger's chain.
func Restore(ctx context.Context, d paths.Dirs, o RestoreOptions) int {
	if !con.DryRun() {
		if code := refuseFlagForAgent("a restore"); code != 0 {
			return code
		}
	}
	f, code := load(d, o.File)
	if f == nil {
		return code
	}
	folder, _, code := backupTo(d, "--from", BackupOptions{To: o.From})
	if code != 0 {
		return code
	}
	if EngineBackups == nil || EngineRestores == nil || EngineLedger == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("no skein-engine is reached from here, so nothing is restored"))
	}
	found, code := newestBackup(ctx, EngineBackups(d.State), f.Project, folder, o.Backup)
	if code != 0 {
		return code
	}
	con.Change("put %s, taken %s ago, in the place of %s's database", ui.Name(found.Path), doctor.Age(time.Since(found.Taken)), f.Project)
	saySince(ctx, EngineLedger(d.State), f.Project, found.Taken)
	if con.DryRun() {
		line := names.Expand(names.Tool+" {restore} --apply --from ") + strconv.Quote(folder) + " --backup " + strconv.Quote(found.Path)
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(line)))
	}
	return restored(ctx, d, f.Project, found.Path)
}

// newestBackup is project's newest backup in folder, which must be named
// where named is not "".
func newestBackup(ctx context.Context, engine spec.EngineBackups, project, folder, named string) (spec.DatabaseBackup, int) {
	var none spec.DatabaseBackup
	last, err := engine.Last(ctx, folder)
	if errors.Is(err, spec.ErrEngineDown) {
		return none, ending.As(ending.Failed, ui.Die("skein-engine does not answer, and its databases are open to it alone, so nothing is restored: %v", err))
	}
	if err != nil {
		return none, ending.As(ending.Failed, ui.Die("what %s holds could not be read: %v", folder, err))
	}
	i := slices.IndexFunc(last, func(b spec.DatabaseBackup) bool { return b.Database == "fleet-"+project })
	switch {
	case i < 0:
		return none, ending.As(ending.Failed, ui.Die("skein-engine does not own %s, so its database is not restored", project))
	case last[i].Error != "":
		return none, ending.As(ending.Failed, ui.Die("the backups of %s's database could not be read: %s", project, last[i].Error))
	case last[i].Path == "":
		return none, ending.As(ending.Failed, ui.Die("no backup of %s's database is in %s", project, folder))
	case named != "" && named != last[i].Path:
		return none, ending.As(ending.Failed, ui.Die("%s is not the newest backup of %s's database any more: read the plan again", named, project))
	}
	return last[i], 0
}

// saySince says what the restored database will not hold. A ledger that
// can't be read is said, and does not stop a restore: a broken database is
// one reason for it.
func saySince(ctx context.Context, door spec.EngineLedger, project string, taken time.Time) {
	n, err := ledgercheck.Since(ctx, door, project, taken)
	if err != nil {
		con.Info("%s", con.Attn("what was written since it was taken can't be read: "+err.Error()))
		return
	}
	con.Info("%s", con.Attn(plural(n, "ledger line", "ledger lines")+" written since it was taken will not be in the restored database; the replaced one is kept beside it"))
}

// restored has the engine restore project's database from backup, says where
// the replaced one is, and checks the ledger's chain in the restored one.
func restored(ctx context.Context, d paths.Dirs, project, backup string) int {
	kept, err := EngineRestores(d.State).Restore(ctx, project, backup)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the restore of %s's database did not finish: %v", project, err))
	}
	if kept != "" {
		con.Info("the replaced database is kept at %s", ui.Name(kept))
	}
	chains, err := ledgercheck.Check(ctx, EngineLedger(d.State), project, "")
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%s's database is restored, and its ledger's chain could not be checked: %v", project, err))
	}
	rep := ledgercheck.Summary(project, chains)
	rep.Say(con.Info, con.Good, con.Bad, con.Attn)
	if rep.Broken() {
		return ending.As(ending.Failed, ui.Die("%s's database is restored, and its ledger's chain breaks", project))
	}
	return ui.End(ui.Done("restored " + project + "'s database"))
}
