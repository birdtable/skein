package service

import (
	"context"
	"errors"
	"io/fs"
	"os"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A person's start is not made to sit out the pause a unit has before it is
// run again. systemd holds a start back while the unit waits to be run
// again, and launchd takes a kickstart and runs nothing until its pause is
// over. Either forgets the pause with the run it was for: systemd as the
// unit is stopped, launchd as the unit is unloaded and loaded again.

// unitSteps are the steps that take a unit past its pause.
type unitSteps struct {
	state       func() (spec.ServiceJob, error)
	stop, start func() error
}

// startNow starts a unit whose manager holds a start back until the pause is
// over: one that waits to be run again, which reads as neither running nor
// stopped with no process, is stopped first. A state that can't be read
// leaves the start as it is.
func (s unitSteps) startNow() error {
	if j, err := s.state(); err == nil && j.Installed && j.Phase == spec.PhaseUnknown && j.PID == 0 {
		if err := s.stop(); err != nil {
			return err
		}
	}
	return s.start()
}

// loadAgain follows a start or a restart that the manager took: a unit that
// still has no process is unloaded and started from file, which loads it.
// One loaded from elsewhere, or not to load at login, has no such file and is
// left as it is, as is one that can't be read or unloaded: its manager has
// the start, and runs it after the pause.
func (s unitSteps) loadAgain(file string) error {
	j, err := s.state()
	if err != nil || !j.Installed || j.PID != 0 || !j.Enabled || j.Path != file {
		return nil //nolint:nilerr // the start was taken; the wait for the Engine says what came of it
	}
	if s.stop() == nil {
		return s.start()
	}
	return nil
}

// steps are label's, over p.
func (h Host) steps(ctx context.Context, label string, p gp.Plan) unitSteps {
	return unitSteps{
		state: func() (spec.ServiceJob, error) { return h.State(ctx, label) },
		stop:  func() error { return gp.Stop(ctx, p, h.runner(label)) },
		start: func() error { return gp.Start(ctx, p, h.runner(label)) },
	}
}

// loadable is label's plan with the unit file on disk as its body, which
// go-proc/service unloads and loads again only as it is there; with no file
// it is the plan that names the label alone.
func (h Host) loadable(label string) (gp.Plan, error) {
	if h.linux() {
		return h.plan(label, nil)
	}
	path, err := h.UnitFile(label)
	if err != nil {
		return gp.Plan{}, err
	}
	body, err := os.ReadFile(path) //nolint:gosec // the person's own LaunchAgents folder
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return gp.Plan{}, err
	}
	return h.plan(label, body)
}
