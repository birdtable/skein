package cmd

// What doctor says of the disk and the folders skein made:
// app/prune measures and reads each with the roster that owns it,
// app/doctor words them, and this prints.

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// readDisk is what doctor says of the disk under d into r: the free space,
// project's scratch, warned of past [guards]' limits, and the folders [disk] watch lists, then every folder skein
// made, with its owner, what file claims and what was not read.
func readDisk(d paths.Dirs, file, project string, r *DoctorReport) {
	disk, past := diskPast(d, project)
	r.Warnings = append(r.Warnings, past...)
	r.Disk = slices.Concat(prune.DoctorDisk(disk, project), readBackups(context.Background(), d, r), doctorSizes(d, r), doctorSchemas(d)) //nolint:forbidigo // the command has no context of its own
	got, missed := prune.Folders(doctor.Registry{}, d)
	r.Dirs = make([]doctor.Folder, 0, len(got))
	for _, f := range slices.Concat(got, prune.Claims(doctor.Registry{}, d, file, project)) {
		r.Dirs = append(r.Dirs, doctor.Folder(f))
	}
	r.Dirs, r.Warnings, r.Unread = doctor.Listed(r.Dirs), append(r.Warnings, doctor.DirWarnings(r.Dirs)...), append(r.Unread, prefixed("the folders: ", missed)...)
}

// printDirs is a line for each project's folder and its owner, then each
// orphan, marked.
func printDirs(folders []doctor.Folder) {
	owned, orphans := doctor.DirLines(folders)
	printEach(con.Note, "dirs: ", ui.Fold(owned))
	printEach(con.Attn, "folder no roster owns: ", ui.Fold(orphans))
}

// prefixed is each of lines after prefix.
func prefixed(prefix string, lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, prefix+l)
	}
	return out
}

// EngineSizes is the read of this machine's databases' sizes from since's
// day on, through skein-engine under a state folder, as the binary wires
// it; nil reads nothing, said.
var EngineSizes func(state string) func(ctx context.Context, since time.Time) ([]spec.DatabaseSize, error) //nolint:gochecknoglobals // the binary's wiring, as EngineRoom

// sizesWait is the longest doctor and the report wait for the sizes: an
// Engine that is stuck leaves them saying so, never hung.
const sizesWait = 2 * time.Second

// errNoEngineHere is a read with no skein-engine wired or no state folder.
var errNoEngineHere = errors.New("no " + spec.EngineTitle + " is reached from here")

// readSizes is the last doctor.GrowthDays of this machine's sizes under d,
// and the error that kept them unread.
func readSizes(d paths.Dirs, now time.Time) ([]spec.DatabaseSize, error) {
	if EngineSizes == nil || d.State == "" {
		return nil, errNoEngineHere
	}
	ctx, cancel := context.WithTimeout(context.Background(), sizesWait) //nolint:forbidigo // bounded by sizesWait; doctor and the report take no context
	defer cancel()
	return EngineSizes(d.State)(ctx, now.AddDate(0, 0, -doctor.GrowthDays))
}

// doctorSizes is doctor's line for each folder [disk] watch lists, then each database, and its warnings into r
// for each growing past [disk] store_growth. Sizes that could not be read
// are said so on the line: an Engine that is not up is not doctor's failure.
func doctorSizes(d paths.Dirs, r *DoctorReport) []string {
	c, _ := thisMachineConfig(d) //nolint:errcheck // doctor says machine.toml's error already; an unread file leaves the default limit and lists no folder
	rows, err := readSizes(d, time.Now())
	if err != nil {
		return append(prune.WatchLines(c.Watch()), sizesUnread(err))
	}
	lines, warnings := doctor.SizeLines(rows, c.StoreGrowth())
	r.Warnings = append(r.Warnings, warnings...)
	return append(prune.WatchLines(c.Watch()), lines...)
}

// EngineSchemas reads each database's record version, tables and views from
// skein-engine under a state folder, as the binary wires it; nil reads
// nothing, said.
var EngineSchemas func(state string) spec.DatabaseSchemasReader //nolint:gochecknoglobals // the binary's wiring, as EngineSizes

// doctorSchemas is doctor's line for each database's record: its version,
// tables and views as the Engine reads them from the open database, or what
// kept them all unread, which is not doctor's failure.
func doctorSchemas(d paths.Dirs) []string {
	err := errNoEngineHere
	if EngineSchemas != nil && d.State != "" {
		ctx, cancel := context.WithTimeout(context.Background(), sizesWait) //nolint:forbidigo // bounded by sizesWait; doctor takes no context
		defer cancel()
		var held []spec.HeldSchema
		if held, err = EngineSchemas(d.State).DatabaseSchemas(ctx); err == nil {
			return doctor.SchemaLines(held)
		}
	}
	return []string{"databases: record versions unread: " + err.Error()}
}

// reportSizes is the report's growth line, or what kept it unread.
func reportSizes(d paths.Dirs, now time.Time) string {
	rows, err := readSizes(d, now)
	if err != nil {
		return sizesUnread(err)
	}
	return doctor.GrowthLine(rows)
}

// sizesUnread is the line of sizes that could not be read, and why.
func sizesUnread(err error) string { return "databases: sizes unread: " + err.Error() }
