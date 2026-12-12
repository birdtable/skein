package main

import (
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/cli/cmd"
)

// wireJobRuns hands skein job --detach and skein job wait the process table's
// two words: start a run in a session of its own, and whether a run's process
// still is the one that started.
func wireJobRuns() {
	cmd.StartJobRun = func(program string, args []string, dir string, env []string, log string) (int, string, error) {
		pid, err := proc.StartDetached(program, args, dir, env, log)
		if err != nil {
			return 0, "", err
		}
		start, _ := proc.Start(pid) //nolint:errcheck // a start that can't be read leaves wait to the pid alone
		return pid, start, nil
	}
	cmd.JobRunAlive = proc.Alive
}
