package cmd

// data: the health of the record, which only the Engine opens: each
// database's size and its newest backup's age. It asks nothing and changes
// nothing; a person's starts a stopped Engine, and says so, as every read of
// the past does.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// DataReport is the record's health: each database the Engine holds, the
// folder backups go to, "" where none is set, and what could not be read.
type DataReport struct {
	Databases []doctor.DatabaseHealth `json:"databases"`
	BackupTo  string                  `json:"backupTo,omitempty"`
	Unread    []string                `json:"unread,omitempty"`
}

// Data says the record's health. A part that could not be read is said and
// fails it.
func Data(ctx context.Context, d paths.Dirs, asJSON bool) int {
	if EngineBackups == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("the data is unread: %v", errNoEngineHere))
	}
	if code := wakeForPast(ctx, d, "to read the data", asJSON); code != 0 {
		return code
	}
	r, err := readData(ctx, d, EngineBackups(d.State))
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the data is unread: %v", err))
	}
	if asJSON {
		code := printJSON(r)
		if len(r.Unread) > 0 {
			code = ending.Code(ending.Failed)
		}
		return code
	}
	return sayData(r)
}

// readData reads the health of every database engine holds; an error is that
// it does not say which it holds.
func readData(ctx context.Context, d paths.Dirs, engine spec.EngineBackups) (DataReport, error) {
	var r DataReport
	held, err := engine.Held(ctx)
	if err != nil {
		return r, err
	}
	sizes, err := readSizes(d, time.Now()) //nolint:contextcheck // bounded by sizesWait, as doctor reads them
	if err != nil {
		r.Unread = append(r.Unread, sizesUnread(err))
	}
	to, backups, err := newestBackups(ctx, d, engine)
	if err != nil {
		r.Unread = append(r.Unread, "backups: "+err.Error())
	}
	r.BackupTo, r.Databases = to, doctor.Health(databasesOf(held), sizes, backups)
	return r, nil
}

// sayData says r, a line a database.
func sayData(r DataReport) int {
	var total int64
	for _, h := range r.Databases {
		con.Info("%s", h.Line(time.Now()))
		if h.Bytes != nil {
			total += *h.Bytes
		}
	}
	for _, u := range r.Unread {
		con.Info("%s", con.Attn(u))
	}
	if r.BackupTo == "" && len(r.Unread) == 0 {
		con.Info("%s", con.Attn(doctor.NoBackup))
	} else if r.BackupTo != "" {
		con.Info("backups go to %s", ui.Name(r.BackupTo))
	}
	if len(r.Unread) > 0 {
		return ending.As(ending.Failed, ui.End(ui.Failed("part of the data could not be read")))
	}
	return ui.End(ui.Done("the store answers: " + plural(len(r.Databases), "database", "databases") + ", " + sizeOf(total)))
}

// machineDatabase is what the Engine and a backup call the machine's own
// database.
const machineDatabase = "machine"

// databasesOf is every database an Engine that owns held's fleets holds, as
// a backup names them: the machine's first.
func databasesOf(held spec.EngineFleets) []string {
	out := []string{machineDatabase}
	for _, f := range held.Fleets {
		out = append(out, "fleet-"+f.Name)
	}
	return out
}

// newestBackups is machine.toml's [backup] to, "" where none is set, and
// each database's newest backup there.
func newestBackups(ctx context.Context, d paths.Dirs, engine spec.EngineBackups) (string, []spec.DatabaseBackup, error) {
	mc, err := thisMachineConfig(d)
	if err != nil || mc.Backup.To == "" {
		return "", nil, err
	}
	folder, err := d.Expand(mc.Backup.To)
	if err != nil {
		return "", nil, err
	}
	found, err := engine.Last(ctx, folder)
	return folder, found, err
}
