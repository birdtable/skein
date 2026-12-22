package cmd

// restore: a fleet's database, or with --machine the machine's, put back from its newest backup, by
// skein-engine, which alone has it open. A dry run until --apply (R1),
// naming the backup, its age and what was written since. Only a person
// applies it: the lines written since leave the record.

import (
	"context"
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
// one the plan named, "" for whichever is newest. Machine is the machine's
// database in place of the fleet's, with no roster read.
type RestoreOptions struct {
	File    string
	From    string
	Backup  string
	Machine bool
}

// A restoreTarget is the database a restore is of: the engine's name for it,
// "" for the machine's, its name among the backups, and what it is called.
type restoreTarget struct{ name, database, of string }

// Restore plans the restore of the database from its newest backup, and with
// --apply has the engine make it, then checks a fleet's ledger chain. The
// machine's database holds no ledger.
func Restore(ctx context.Context, d paths.Dirs, o RestoreOptions) int {
	if !con.DryRun() {
		if code := refuseFlagForAgent(ctx, "a restore"); code != 0 {
			return code
		}
	}
	t := restoreTarget{database: "machine", of: "the machine's database"}
	if !o.Machine {
		f, code := load(d, o.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
		if f == nil {
			return code
		}
		t = restoreTarget{f.Project, "fleet-" + f.Project, f.Project + "'s database"}
	}
	folder, _, code := backupTo(d, "--from", BackupOptions{To: o.From})
	if code != 0 {
		return code
	}
	if EngineBackups == nil || EngineRestores == nil || EngineLedger == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("no skein-engine is reached from here, so nothing is restored"))
	}
	found, err := ledgercheck.Newest(ctx, EngineBackups(d.State), t.database, t.of, folder, o.Backup)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	con.Change("put %s, taken %s ago, in the place of %s", ui.Name(found.Path), doctor.Age(time.Since(found.Taken)), t.of)
	if o.Machine {
		con.Info("%s", con.Attn("what was written to it since it was taken will not be in the restored database; the replaced one is kept beside it"))
	} else {
		saySince(ctx, EngineLedger(d.State), t.name, found.Taken)
	}
	if con.DryRun() {
		line := names.Expand(names.Tool+" {restore} --apply --from ") + strconv.Quote(folder) + " --backup " + strconv.Quote(found.Path)
		if o.Machine {
			line += " --machine"
		}
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(line)))
	}
	return restored(ctx, d, t, found.Path)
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

// restored has the engine restore t from backup, says where the replaced one
// is, and checks the ledger's chain in a fleet's restored one.
func restored(ctx context.Context, d paths.Dirs, t restoreTarget, backup string) int {
	project := t.name
	kept, err := EngineRestores(d.State).Restore(ctx, project, backup)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the restore of %s did not finish: %v", t.of, err))
	}
	if kept != "" {
		con.Info("the replaced database is kept at %s", ui.Name(kept))
	}
	if project == "" {
		return ui.End(ui.Done("restored " + t.of))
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
