// Package clirun owns the run log's file in skein's state folder,
// cli-runs.jsonl: where it is, and its move aside once it is full.
// The records in it are go-run runlog's. It is the build's
// spec.RunRecords, and the file's one writer.
package clirun

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/birdtable/go-run/runlog"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// FileName is the run log's file in skein's state folder, never the
// ledger's runs.jsonl.
const FileName = "cli-runs.jsonl"

// Limit is the size past which MoveAside moves the log to its one old
// name: two files of it at most. A test sets it lower.
var Limit int64 = 8 << 20 //nolint:gochecknoglobals // test seam: a test sets it lower

// Path is the run log's path, under d's state folder.
func Path(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errors.New("skein's state folder is not known")
	}
	return filepath.Join(d.State, FileName), nil
}

// MoveAside moves the log at path, a plain file past Limit, to path+".1",
// over the one there. Each record line is a whole run, so a run still
// writing after the move loses nothing. A log it cannot read or move is
// left: the next line goes on it.
func MoveAside(path string) {
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Size() >= Limit {
		_ = os.Rename(path, path+".1") //nolint:errcheck,forbidigo // a log not moved grows one run more; a move, which go-files has none of (ruled kept, #3472)
	}
}

// Wire makes the file under a state folder the build's run records, and
// returns a function that puts back what was wired before.
func Wire() func() { return spec.RegisterRunRecords(Records) }

// Records is the run log under the state folder state.
func Records(state string) (spec.RunRecords, error) {
	p, err := Path(paths.Dirs{State: state})
	if err != nil {
		return nil, err
	}
	return file{p}, nil
}

// file is the run log at path.
type file struct{ path string }

// Begin implements spec.RunRecords, moving a full log aside first.
func (f file) Begin(argv []string) (spec.RunRecord, error) {
	MoveAside(f.path)
	h, err := runlog.Log{Path: f.path}.Begin(argv, nil)
	if err != nil {
		return nil, err
	}
	return h, nil
}

// Where implements spec.RunRecords.
func (f file) Where() string { return f.path }
