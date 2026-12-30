package proc

import (
	"errors"
	"fmt"
	"os"

	gp "github.com/birdtable/go-proc/proc"
)

// StartDetached starts program with args in dir, in a session of its own, so
// the command that started it ends and it runs on, with env and its output
// in log, a file that is not there yet. It is the pid of the process it started and that process's
// start, "" where the table does not say it.
func StartDetached(program string, args []string, dir string, env []string, log string) (pid int, start string, err error) {
	leader, start, err := startDetached(program, args, dir, env, log)
	if err != nil {
		return 0, "", err
	}
	return leader.Pid(), start, nil
}

// startDetached is StartDetached, and hands on the process itself, which a
// caller that stays can wait for.
func startDetached(program string, args []string, dir string, env []string, log string) (*gp.Leader, string, error) {
	// never O_APPEND: Go's append handle on Windows may append and not write,
	// which Git Bash reads as no output at all, so a shell's echo fails and a
	// green command exits 1
	out, err := os.OpenFile(log, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // a run's own log in skein's state folder
	if err != nil {
		return nil, "", fmt.Errorf("the run's log: %w", err)
	}
	defer out.Close() //nolint:errcheck // the process holds its own copy
	tree, err := gp.Start(brokenAway(program, args, dir, env, out))
	switch {
	case errors.Is(err, gp.ErrNoBreakaway):
		return nil, "", fmt.Errorf("this shell runs in a Windows job that lets no program leave it, so the run would end with this shell: run it without --detach (%w)", err)
	case err != nil:
		return nil, "", err
	case tree.Leader == nil:
		return nil, "", fmt.Errorf("%s was not started", program)
	}
	start, _ := Start(tree.Leader.Pid()) //nolint:errcheck // a start that can't be read leaves a wait to the pid alone
	return tree.Leader, start, nil
}

// brokenAway is how StartDetached starts a run: Breakaway takes it out of
// every Windows job the caller sits in, one of which ends the run with the
// tool call that started it. AllowBreakaway lets a program of the run leave
// the run's own job in turn, as the Engine's start does for a session host; the
// job its command sits in lets it too (tmux.HoldJob, spec.LettingLeave).
// Neither changes anything on any other system.
func brokenAway(program string, args []string, dir string, env []string, out *os.File) gp.Detached {
	return gp.Detached{Path: program, Args: args, Dir: dir, Env: env, Output: out, Breakaway: true, AllowBreakaway: true}
}
