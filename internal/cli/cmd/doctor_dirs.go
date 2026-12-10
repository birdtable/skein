package cmd

// What doctor says of the disk and the folders skein made:
// app/prune measures and reads each with the roster that owns it,
// app/doctor words them, and this prints.

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// readDisk is what doctor says of the disk under d into r: the free space,
// project's scratch and the shared caches, then every folder skein
// made, with its owner, what file claims and what was not read.
func readDisk(d paths.Dirs, file, project string, r *DoctorReport) {
	r.Disk = slices.Concat(prune.DoctorDisk(diskLines(d, project, false), project, os.Getenv, d.Home, os.UserCacheDir), readBackups(context.Background(), d, r), doctorSizes(d, r)) //nolint:forbidigo // cli.config.3 and .5: other tools' variables and cache folders, which no skein helper holds
	got, missed := prune.Folders(doctor.Registry{}, d)
	r.Dirs = make([]doctor.Folder, 0, len(got))
	for _, f := range slices.Concat(got, prune.Claims(doctor.Registry{}, d, file, project)) {
		r.Dirs = append(r.Dirs, doctor.Folder(f))
	}
	r.Dirs, r.Warnings, r.Unread = doctor.Listed(r.Dirs), append(r.Warnings, doctor.DirWarnings(r.Dirs)...), append(r.Unread, prefixed("the folders: ", missed)...)
	r.Warnings = append(r.Warnings, compactWarnings(d, r)...)
}

// printDirs is a line for each project's folder and its owner, then each
// orphan, marked.
func printDirs(folders []doctor.Folder) {
	owned, orphans := doctor.DirLines(folders)
	printEach(con.Note, "dirs: ", owned)
	printEach(con.Attn, "folder no roster owns: ", orphans)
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
var errNoEngineHere = errors.New("no skein-engine is reached from here")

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

// doctorSizes is doctor's line for each database, and its warnings into r
// for each growing past [disk] store_growth. Sizes that could not be read
// are said so on the line: an Engine that is not up is not doctor's failure.
func doctorSizes(d paths.Dirs, r *DoctorReport) []string {
	rows, err := readSizes(d, time.Now())
	if err != nil {
		return []string{sizesUnread(err)}
	}
	c, _ := thisMachineConfig(d) //nolint:errcheck // doctor says machine.toml's error already; an unread file leaves the default limit
	lines, warnings := doctor.SizeLines(rows, c.StoreGrowth())
	r.Warnings = append(r.Warnings, warnings...)
	return lines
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
