package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// foreignEngines is doctor's line for each skein-engine that runs and is not
// the one the engine's lock in d's state folder names, as a test leaves one
// behind. A list or a note that can't be read is said, never taken for none
// (R5). A build with no process table wired says nothing.
func foreignEngines(ctx context.Context, d paths.Dirs) []string {
	procs, err := spec.WiredProcesses()
	if err != nil || d.State == "" {
		return nil
	}
	a, ok := procs.(spec.ArgsReader)
	if !ok {
		return nil
	}
	unread := func(err error) []string {
		return []string{fmt.Sprintf("whether another %s runs is not read: %v", spec.EngineProgram, err)}
	}
	runs, err := a.Args(ctx, spec.EngineProgram)
	if err != nil {
		return unread(err)
	}
	if len(runs) == 0 {
		return nil
	}
	path := filepath.Join(d.State, spec.EngineLockName)
	own, _, err := lock.Holder(path + ".note")
	if err != nil && !errors.As(err, new(lock.Held)) {
		return unread(err)
	}
	var out []string
	for _, r := range runs {
		if r.PID != own.By && len(r.Argv) > 0 {
			out = append(out, fmt.Sprintf("another %s runs, process %d (%s): it is not the one holding %s, and it holds its memory until it is ended", spec.EngineProgram, r.PID, r.Argv[0], path))
		}
	}
	return out
}
