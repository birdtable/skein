package proc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// StartEngine starts program, the Engine's, as a person's terminal would:
// detached, in a session of its own, so the command that started it ends
// and it runs on, with env and its output added to log. It is the process
// it started, and says when that ends; the Engine's own lock keeps it to one
// per user.
func StartEngine(program, log string, env []string) (spec.EngineStarted, error) {
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return spec.EngineStarted{}, fmt.Errorf("the Engine's log folder: %w", err)
	}
	said := saidOf(log, spec.EngineLogFile, spec.EngineProgram)
	out, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the Engine's own log in skein's state folder
	if err != nil {
		return spec.EngineStarted{}, fmt.Errorf("the Engine's log: %w", err)
	}
	defer out.Close() //nolint:errcheck // the Engine holds its own copy
	tree, err := startRaised(engineDetached(program, env, out))
	if err != nil {
		return spec.EngineStarted{}, startErr(err)
	}
	if tree.Leader == nil {
		return spec.EngineStarted{}, fmt.Errorf("%s was not started", program)
	}
	s := started(tree)
	s.Said = said
	return s, nil
}

// startRaised starts d at the priority it asks, and at its starter's where
// the system raises none back (Unix, for a nice).
func startRaised(d gp.Detached) (gp.Tree, error) {
	tree, err := gp.Start(d)
	if errors.Is(err, gp.ErrNotHeld) {
		d.Priority = gp.PriorityNormal
		tree, err = gp.Start(d)
	}
	return tree, err
}

// started is the Engine tree leads, its Ended closed once its process has
// ended.
func started(tree gp.Tree) spec.EngineStarted {
	ended := make(chan struct{})
	go func() {
		if _, err := tree.Leader.Wait(); err == nil { // a wait that failed says nothing of the process
			close(ended)
		}
	}()
	return spec.EngineStarted{PID: tree.Leader.Pid(), Ended: ended}
}

// NoWayOut is how the refusal opens where a Windows job lets nothing leave it:
// the Engine was not started, and this terminal can't start it.
const NoWayOut = "this shell runs in a Windows job that lets no program leave it"

// startErr is a failed start's err, with the way out where a Windows job
// lets nothing leave it. An Engine started inside that job could end with it,
// so none is started there.
func startErr(err error) error {
	if errors.Is(err, gp.ErrNoBreakaway) {
		return fmt.Errorf(NoWayOut+", and the Engine could end with it: run %s in a new terminal window, opened from the Start menu (%w)", reasons.StartEngine(), err)
	}
	return err
}

// engineDetached is how StartEngine starts the Engine. Breakaway takes it out
// of every job the starting command sits in, so an Engine a skein command
// auto-starts inside a psmux pane's kill-on-close job does not die when that
// pane closes; AllowBreakaway lets the worker it starts, and the session host
// below that, break away in turn (go-proc Detached docs). Where one of those
// jobs allows no breakaway nothing is started (startErr). Both are no-ops off
// Windows. PriorityReset gives it the system's ordinary priority where its
// starter runs lower, as in a heavy job, so it gets the processor before
// builds and tests.
func engineDetached(program string, env []string, out *os.File) gp.Detached {
	return gp.Detached{Path: program, Env: env, Output: out, Breakaway: true, AllowBreakaway: true, Priority: gp.PriorityReset}
}
