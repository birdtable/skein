package cmd

// restore: a fleet's database, or with --machine-db the machine's, put back from its newest backup, by
// skein-database, which alone has it open. It names the backup, its age and
// what was written since, and goes on once the backup's name is given (R1).
// Only a person restores: the lines written since leave the record.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/ledgercheck"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineRestores is the restore of a database of state, a state folder, as
// cmd/skein wires it; nil asks nothing.
var EngineRestores func(state string) spec.EngineRestores //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// RestoreLedger is a fleet's ledger as a restore reads it, from
// skein-database, so a restore needs no Engine; cmd/skein wires it.
var RestoreLedger func(state string) spec.EngineLedger //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// RestoreOptions are restore's arguments: File is the roster, From the
// folder of the backups, "" for machine.toml's [backup] to, and Backup the
// one to restore, "" for the newest. Machine is the machine's database in
// place of the fleet's, with no roster read. The backup's name is asked for:
// Yes gives it in advance, Preview says the plan alone, and JSON says it in
// its machine-readable form.
type RestoreOptions struct {
	File    string
	From    string
	Backup  string
	Machine bool
	Yes     bool
	Preview bool
	JSON    bool
}

// A restoreTarget is the database a restore is of: its fleet, "" for
// the machine's, its name among the backups, and what it is called.
type restoreTarget struct{ name, database, of string }

// Restore plans the restore of the database from a backup, and once its name
// is given has skein-database make it, then checks a fleet's ledger chain. The
// machine's database holds no ledger.
func Restore(ctx context.Context, d paths.Dirs, o RestoreOptions) int {
	if code := refuseFlagForAgent(ctx, "a restore"); code != 0 {
		return code
	}
	t := restoreTarget{database: machineDatabase, of: "the machine's database"}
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
	if EngineBackups == nil || EngineRestores == nil || RestoreLedger == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("%v, so nothing is restored", errNoDatabaseHere))
	}
	return askedRestore(ctx, d, t, folder, o)
}

// written is what was written to a database since a backup of it: the
// ledger's lines, or why they can't be counted, and "" for a count.
type written struct {
	lines int
	why   string
}

// linesSince is what t was written since found was taken. The machine's
// database has no ledger to count.
func linesSince(ctx context.Context, d paths.Dirs, t restoreTarget, found spec.DatabaseBackup) written {
	if t.name == "" {
		return written{why: "the machine's database keeps no history"}
	}
	n, err := ledgercheck.Since(ctx, RestoreLedger(d.State), t.name, found.Taken)
	if err != nil {
		return written{why: err.Error()}
	}
	return written{lines: n}
}

// sayRestore says the plan: the backup, its age, and what the restored
// database will not hold. A ledger that can't be read is said, and does not
// stop a restore: a broken database is one reason for it.
func sayRestore(t restoreTarget, found spec.DatabaseBackup, since written) {
	con.Change("put %s, taken %s ago, in the place of %s", ui.Name(found.Path), doctor.Age(time.Since(found.Taken)), t.of)
	switch {
	case t.name == "":
		con.Info("%s", con.Attn("what was written to it since it was taken will not be in the restored database; the replaced one is kept beside it"))
	case since.why != "":
		con.Info("%s", con.Attn("what was written since it was taken can't be read: "+since.why))
	default:
		con.Info("%s", con.Attn(plural(since.lines, "line of history", "lines of history")+" written since it was taken will not be in the restored database; the replaced one is kept beside it"))
	}
}

// restored has skein-database restore t from backup, says where the replaced one
// is, and in a fleet's restored one says what its history says of the
// restore, the work set aside among it, and checks the history's chain.
func restored(ctx context.Context, d paths.Dirs, t restoreTarget, backup string) int {
	project, asked := t.name, time.Now().Truncate(time.Second)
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
	chains, err := ledgercheck.Check(ctx, RestoreLedger(d.State), project, "")
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%s's database is restored, and its history's chain could not be checked: %v", project, err))
	}
	gap, err := ledgercheck.Gap(ctx, RestoreLedger(d.State), project, asked)
	switch {
	case err != nil:
		con.Info("%s", con.Attn("what the restore kept and set aside can't be read: "+err.Error()))
	case gap != "":
		con.Info("%s", gap)
	}
	rep := ledgercheck.Summary(project, chains)
	rep.Say(con.Info, con.Good, con.Bad, con.Attn)
	if rep.Broken() {
		return ending.As(ending.Failed, ui.Die("%s's database is restored, and its history's chain breaks", project))
	}
	return ui.End(ui.Done("restored " + project + "'s database"))
}
