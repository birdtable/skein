package prune

// The folders machine.toml's [disk] watch lists, which every fleet on the
// machine may share: skein measures them and never cleans them (the
// operator, 30 Nov).

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/birdtable/skein/internal/facts/agentdir"
)

// shared is said after every shared cache.
const shared = "shared by every fleet, never cleaned by skein: leave it while a fleet runs"

// DoctorDisk is doctor's disk lines: disk, what Said says of project, its
// first line alone where there is no project.
func DoctorDisk(disk []string, project string) []string {
	if project == "" {
		disk = disk[:min(len(disk), 1)]
	}
	return disk
}

// WatchLines is a line for each folder of watch, the folders machine.toml's
// [disk] watch lists, sized. skein names no tool's cache: which ones fill
// the disk is the machine's to say.
func WatchLines(watch []string) []string {
	lines := make([]string, 0, len(watch))
	for _, dir := range watch {
		lines = append(lines, "watch "+dir+": "+cacheSize(dir, diskEntries))
	}
	return lines
}

// WatchedSize is what dir, a folder [disk] watch lists, holds: its size, that
// it is not there, or why it was not read.
func WatchedSize(dir string) string {
	says, _ := sizeOf(dir, diskEntries)
	return says
}

// cacheSize is WatchedSize for doctor, with where dir is and whose, walking at most maxEntries; a folder not
// read says so, never 0 (R5).
func cacheSize(dir string, maxEntries int) string {
	switch says, held := sizeOf(dir, maxEntries); {
	case held:
		return says + " at " + dir + ", " + shared
	case says == notThere:
		return "none at " + dir
	default:
		return says
	}
}

// notThere is a watched folder's size where there is no such folder.
const notThere = "not there"

// sizeOf is what dir holds, and whether it was measured.
func sizeOf(dir string, maxEntries int) (says string, held bool) {
	if !filepath.IsAbs(dir) {
		return "not read: no folder is known for it", false
	}
	s, err := agentdir.Size(dir, maxEntries)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return notThere, false
	case err != nil:
		return "not read: " + err.Error(), false
	}
	return sized(s.Bytes, s.AtLeast), true
}
