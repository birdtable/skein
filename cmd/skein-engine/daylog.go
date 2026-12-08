package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/adapters/daylog"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// dayLog sends this process's streams to the Engine's day log in skein's
// state folder, a new file each midnight and [engine] log_keep kept, until
// the func it returns runs, where its starter set spec.EngineDayLogEnv. A
// run from a terminal, or a test's, keeps its streams. It fails open (R9):
// with no state folder the streams stay as they are, and with a machine
// file it can't read it keeps the default and says why in the log.
func dayLog(getenv func(string) string) func() {
	if getenv(spec.EngineDayLogEnv) == "" {
		return func() {}
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil || d.State == "" {
		return func() {}
	}
	dir := filepath.Join(d.State, names.Engine)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}
	}
	keep, why := logKeep(d)
	stop := daylog.StreamsKeeping(filepath.Join(dir, spec.EngineLogFile), keep)
	if why != nil {
		_, _ = fmt.Fprintf(os.Stderr, "%s: %v; it keeps %d days of its log\n", name, why, keep) //nolint:forbidigo // the day log, which now holds the stream
	}
	return stop
}

// logKeep is [engine] log_keep from the machine file under d, the default
// where there is none, and why where it could not be read.
func logKeep(d paths.Dirs) (int, error) {
	path, err := machine.ConfigPath(d)
	if err != nil {
		return machine.DefaultEngineLogKeep, err
	}
	c, err := machine.ReadConfig(path)
	switch {
	case errors.Is(err, machine.ErrNoConfig):
		return machine.DefaultEngineLogKeep, nil
	case err != nil:
		return machine.DefaultEngineLogKeep, fmt.Errorf("its machine file %s was not read: %w", path, err)
	}
	return c.Engine.LogKeepOr(), nil
}
