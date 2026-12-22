package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// restAfter is how long the Engine goes with nothing needing it before it
// stops itself, as the machine file under d says it now: [engine]
// rest_after, its default without a file or where the file can't be read.
func restAfter(d paths.Dirs) func() time.Duration {
	return func() time.Duration {
		if path, err := machine.ConfigPath(d); err == nil {
			if c, err := machine.ReadConfig(path); err == nil {
				return c.Engine.Rests()
			}
		}
		return machine.Engine{}.Rests()
	}
}

// jobRuns is a job of the machine file under d that holds a slot now or
// waits for one, "" for none: the Engine keeps its run when it ends.
func jobRuns(d paths.Dirs) func() (string, error) {
	return func() (string, error) {
		path, err := machine.ConfigPath(d)
		if err != nil {
			return "", err
		}
		c, err := machine.ReadConfig(path)
		if errors.Is(err, machine.ErrNoConfig) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		for _, name := range slices.Sorted(maps.Keys(c.Jobs)) {
			dir, err := jobs.DirOf(d, name, c.Jobs[name])
			if err != nil {
				return "", err
			}
			st, err := jobs.Read(dir, c.Jobs[name].Slots)
			if err != nil {
				return "", fmt.Errorf("%s's slots: %w", name, err)
			}
			if len(st.Holders)+len(st.Waiting) > 0 {
				return name, nil
			}
		}
		return "", nil
	}
}
