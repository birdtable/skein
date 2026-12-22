package proc

import (
	"fmt"
	"os"
	"path/filepath"

	gp "github.com/birdtable/go-proc/proc"
)

// StartEngine starts program, the Engine's, as a person's terminal would:
// detached, in a session of its own, so the command that started it ends
// and it runs on, with env and its output added to log. It is the process
// it started; the Engine's own lock keeps it to one per user.
func StartEngine(program, log string, env []string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return 0, fmt.Errorf("the Engine's log folder: %w", err)
	}
	out, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the Engine's own log in skein's state folder
	if err != nil {
		return 0, fmt.Errorf("the Engine's log: %w", err)
	}
	defer out.Close() //nolint:errcheck // the Engine holds its own copy
	tree, err := gp.Start(engineDetached(program, env, out))
	if err != nil {
		return 0, err
	}
	if tree.Leader == nil {
		return 0, fmt.Errorf("%s was not started", program)
	}
	return tree.Leader.Pid(), nil
}

// engineDetached is how StartEngine starts the Engine. Breakaway takes it out
// of every job the starting command sits in, so an Engine a skein command
// auto-starts inside a psmux pane's kill-on-close job does not die when that
// pane closes; AllowBreakaway lets the worker it starts, and the session host
// below that, break away in turn (go-proc Detached docs). Both are no-ops off
// Windows.
func engineDetached(program string, env []string, out *os.File) gp.Detached {
	return gp.Detached{Path: program, Env: env, Output: out, Breakaway: true, AllowBreakaway: true}
}
