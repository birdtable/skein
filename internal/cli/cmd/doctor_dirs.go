package cmd

// What doctor says of the disk and the folders skein made (#3481; G-526,
// #2504): app/prune measures and reads each with the roster that owns it,
// app/doctor words them, and this prints.

import (
	"context"
	"os"
	"slices"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// readDisk is what doctor says of the disk under d into r: the free space,
// project's scratch and the shared caches (#3481), then every folder skein
// made, with its owner, what file claims (#2505) and what was not read.
func readDisk(d paths.Dirs, file, project string, r *DoctorReport) {
	r.Disk = append(prune.DoctorDisk(diskLines(d, project), project, os.Getenv, d.Home, os.UserCacheDir), readBackups(context.Background(), d, r)...) //nolint:forbidigo // cli.config.3 and .5: other tools' variables and cache folders, which no skein helper holds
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
