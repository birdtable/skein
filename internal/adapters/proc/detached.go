package proc

import (
	"fmt"
	"os"
	"path/filepath"

	gp "github.com/birdtable/go-proc/proc"
)

// StartDetached starts program with args as StartEngine starts the Engine:
// in a session of its own, so the command that started it ends and it runs
// on, with env, in dir, and its output added to log. It is the pid of the
// process it started.
func StartDetached(program string, args []string, dir string, env []string, log string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return 0, fmt.Errorf("the log's folder: %w", err)
	}
	out, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // a run's own log in skein's state folder
	if err != nil {
		return 0, fmt.Errorf("the log: %w", err)
	}
	defer out.Close() //nolint:errcheck // the process holds its own copy
	tree, err := gp.Start(gp.Detached{Path: program, Args: args, Dir: dir, Env: env, Output: out})
	if err != nil {
		return 0, err
	}
	if tree.Leader == nil {
		return 0, fmt.Errorf("%s was not started", program)
	}
	return tree.Leader.Pid(), nil
}
