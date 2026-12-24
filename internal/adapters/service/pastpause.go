package service

import (
	"context"
	"errors"
	"io/fs"
	"os"

	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A unit has a pause before it is run again, and a manager can hold a
// person's start or restart back for what is left of it, the call with it. A
// unit that was stopped has none left: started after a stop, it runs at once.
// So a start that finds no process, and every restart, is a stop and then a
// start, on every system alike.

// unitSteps are the steps that run a unit past its pause.
type unitSteps struct {
	state func() (spec.ServiceJob, error)
	// stop and start go on where the command that asked is interrupted: a
	// unit stopped to be started again is not left stopped.
	stop, start func() error
	// plain is the manager's own start or restart, for a unit that could not
	// be started again once it was stopped.
	plain func() error
}

// run stops the unit and starts it. One that runs is left to plain unless
// ends, and so is one whose state can't be read or that a stop would lose.
func (s unitSteps) run(file string, ends bool) error {
	j, err := s.state()
	if err != nil || j.PID != 0 && !ends || !startsAgain(j, file) {
		return s.plain()
	}
	if err := s.stop(); err != nil {
		return err
	}
	return s.start()
}

// startsAgain is whether the unit j can be started once it is stopped: it was
// loaded from file and starts at login. One loaded from elsewhere, or switched
// off at login, may have no file to be loaded from again. One that waits to be
// run again, which reads as neither running nor stopped with no process, is
// its manager's to hold whatever its file.
func startsAgain(j spec.ServiceJob, file string) bool {
	return j.Installed && (j.Enabled && j.Path == file || j.Phase == spec.PhaseUnknown && j.PID == 0)
}

// runNow runs label past its pause (unitSteps.run), with plain as its own
// way where that can't be.
func (h Host) runNow(ctx context.Context, label string, plain act, ends bool) error {
	p, err := h.loadable(label)
	if err != nil {
		return err
	}
	whole := context.WithoutCancel(ctx) // each call of the tool has its own limit
	return unitSteps{
		state: func() (spec.ServiceJob, error) { return h.State(ctx, label) },
		stop:  func() error { return gp.Stop(whole, p, h.runner(label)) },
		start: func() error { return gp.Start(whole, p, h.runner(label)) },
		plain: func() error { return plain(ctx, p, h.runner(label)) },
	}.run(p.Files[0].Path, ends)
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
