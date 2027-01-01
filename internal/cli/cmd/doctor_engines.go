package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// foreignPrograms is doctor's line for each skein-engine and skein-database
// that runs and is not the one its lock in d's state folder names, as a test
// leaves one behind. A list or a note that can't be read is said, never taken
// for none (R5). A build with no process table wired says nothing.
func foreignPrograms(ctx context.Context, d paths.Dirs) []string {
	procs, err := spec.WiredProcesses()
	if err != nil || d.State == "" {
		return nil
	}
	a, ok := procs.(spec.ArgsReader)
	if !ok {
		return nil
	}
	return append(foreign(ctx, a, programs.Engine(), filepath.Join(d.State, spec.EngineLockName)),
		foreign(ctx, a, programs.Database(), filepath.Join(d.State, spec.DatabaseLockName))...)
}

// foreign is foreignPrograms for one program, whose lock is at path.
func foreign(ctx context.Context, a spec.ArgsReader, program programs.Part, path string) []string {
	unread := func(err error) []string {
		return []string{fmt.Sprintf("whether another %s runs is not read: %v", program.Title, err)}
	}
	runs, err := a.Args(ctx, program.Name)
	if err != nil {
		return unread(err)
	}
	if len(runs) == 0 {
		return nil
	}
	own, _, err := lock.Holder(path + ".note")
	if err != nil && !errors.As(err, new(lock.Held)) {
		return unread(err)
	}
	var out []string
	for _, r := range runs {
		if r.PID != own.By && len(r.Argv) > 0 {
			out = append(out, fmt.Sprintf("another %s runs, process %d (%s): it is not the one holding %s, and it holds its memory until it is ended", program.Title, r.PID, r.Argv[0], path))
		}
	}
	return out
}
