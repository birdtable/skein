package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The schedule is the machine file's [backup] as it reads now: none without
// the file or without an every, and a file that can't be read is an error.
//
// What it costs when this fails: backups a person did not ask for, or ones
// they asked for that are silently not made.
func TestTheScheduleIsTheMachineFilesBackup(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	read := backupSchedule(paths.Dirs{Home: root, Config: root})
	for _, c := range []struct {
		file string
		want spec.BackupSchedule
		bad  bool
	}{
		{file: "", want: spec.BackupSchedule{}},
		{file: "[backup]\nto = \"~/b\"\nevery = \"never\"\n", want: spec.BackupSchedule{To: filepath.Join(root, "b"), Keep: 7}},
		{file: "[backup]\nto = \"~/b\"\nevery = \"6h\"\nkeep = 2\n", want: spec.BackupSchedule{To: filepath.Join(root, "b"), Every: 6 * time.Hour, Keep: 2}},
		{file: "[backup]\nevery = \"6h\"\n", bad: true},
		{file: "[backup]\nto = \"~/b\"\nevery = \"daily\"\n", bad: true},
	} {
		if c.file != "" {
			if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := read()
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%q: %+v, %v; want %+v", c.file, got, err, c.want)
		}
	}
}

// The job history's keep is the machine file's [engine] job_history_days,
// read at each call, and its default without a file or with one that can't
// be read.
//
// What it costs when this fails: skein job's runs are dropped sooner than a
// person set, or kept for longer than they asked.
func TestTheJobHistoryKeepIsTheMachineFiles(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	keep := jobHistoryKeep(paths.Dirs{Home: root, Config: root})
	day := 24 * time.Hour
	for _, c := range []struct {
		file string
		want time.Duration
	}{
		{file: "", want: 90 * day},
		{file: "[engine]\njob_history_days = 3\n", want: 3 * day},
		{file: "[engine]\njob_history_days = 0\n", want: 90 * day},
	} {
		if c.file != "" {
			if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := keep(); got != c.want {
			t.Errorf("%q: kept %s, want %s", c.file, got, c.want)
		}
	}
}
