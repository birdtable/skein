package cmd

// export: an owned fleet's database written to Parquet by skein-engine,
// which alone has it open, into a new folder beside the database, and
// checked before it answers. A dry run until --apply (R1), naming the fleet
// and the export's name, which the --apply line repeats.

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineExports is the export of an owned fleet's database by the engine
// whose state folder is state, as cmd/skein wires it; nil asks no engine.
var EngineExports func(state string) spec.EngineExports //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// exportStamp is the layout of an export's name when none is given: the
// time it was planned, in UTC, to the second.
const exportStamp = "20060102T150405Z"

// ExportOptions are export's arguments: Fleet, the fleet whose database is
// exported, "" for File's, Name, the export's folder, "" for the time in UTC,
// and To, the folder a new one of the fleet's name and the time goes in, ""
// for beside the database. Data is data export's, whose lines name it,
// and JSON the plan in its machine-readable form.
type ExportOptions struct {
	File  string
	Fleet string
	Name  string
	To    string
	Data  bool
	JSON  bool
}

// exportPlan is export's --json: the fleet, and the export's new folder, by
// its name beside the database or its full path.
type exportPlan struct {
	Fleet  string `json:"fleet"`
	Folder string `json:"folder"`
}

// Export plans an export of a fleet's database, and with --apply has
// skein-engine write it, check it and say what it holds.
func Export(ctx context.Context, d paths.Dirs, o ExportOptions) int {
	if o.JSON && !con.DryRun() {
		return jsonActs("--apply")
	}
	if o.Fleet == "" {
		f, code := load(d, o.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
		if f == nil {
			return code
		}
		o.Fleet = f.Project
	}
	if !paths.IsName(o.Fleet) {
		return ending.As(ending.Usage, ui.Die("%q is not a fleet's name", o.Fleet))
	}
	name, where, code := exportFolder(o)
	if code != 0 {
		return code
	}
	if o.JSON {
		return printJSON(exportPlan{Fleet: o.Fleet, Folder: name})
	}
	con.Change("export %s's database to Parquet, one file a table, as %s", o.Fleet, ui.Name(name))
	con.Info("%s", con.Note("skein-engine writes it "+where+" and checks it before it answers; a fleet it does not own is not exported"))
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", exportLine(o, name)))
	}
	return exported(ctx, d, o.Fleet, name)
}

// exportFolder is what o's export is called, its name beside the database or
// its full path under --to, and where that is, in the plan's words. A code
// other than 0 is a refusal it has said.
func exportFolder(o ExportOptions) (name, where string, code int) {
	name = o.Name
	if name == "" {
		name = time.Now().UTC().Format(exportStamp)
	}
	if name == "." || name != filepath.Base(name) || !filepath.IsLocal(name) {
		return "", "", ending.As(ending.Usage, ui.Die("--name %q is not one folder's name: an export is named with no path in it", name))
	}
	if o.To == "" {
		return name, "beside the database, under exports,", 0
	}
	to, err := filepath.Abs(o.To)
	if err != nil {
		return "", "", ending.As(ending.Failed, ui.Die("the folder %s can't be read: %v", o.To, err))
	}
	return filepath.Join(to, o.Fleet+"-"+name), "there", 0
}

// exportLine is the line that makes the export planned as name.
func exportLine(o ExportOptions, name string) string {
	if o.Data {
		return applyLine(names.Expand(names.Tool+" {data} {export} --fleet ") + o.Fleet + " --apply")
	}
	line := names.Expand(names.Tool+" {export} ") + o.Fleet + " --name " + strconv.Quote(name) + " --apply"
	if o.Name == "" {
		// The line typed has no name, and run again it would take another
		// time's: the plan's name is in this line alone.
		return line
	}
	return applyLine(line)
}

// exported has the Engine export fleet's database as name, and says what the
// export holds.
func exported(ctx context.Context, d paths.Dirs, fleet, name string) int {
	if EngineExports == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("no skein-engine is reached from here, so nothing is exported"))
	}
	if code := wakeForPast(ctx, d, "to read the records", false); code != 0 {
		return code
	}
	made, err := EngineExports(d.State).Export(ctx, fleet, name)
	if errors.Is(err, spec.ErrEngineDown) {
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("skein-engine does not answer, and the database is open to it alone, so nothing is exported: %v", err)))
	}
	if err != nil {
		return because(engineCause(err), ending.As(ending.Failed, ui.Die("the export was not made: %v", err)))
	}
	var rows int64
	for _, t := range made.Tables {
		rows += t.Rows
		con.Info("%s  %d rows", t.Name, t.Rows)
	}
	con.Info("%s", ui.Name(made.Folder))
	return ui.End(ui.Done("exported " + strconv.Itoa(len(made.Tables)) + " tables, " + strconv.FormatInt(rows, 10) + " rows, checked"))
}
