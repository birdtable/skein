package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// unloadElsewhere boots out the Engine's label where it is loaded from
// another file, one Engine per user, and returns the job as it is then.
func unloadElsewhere(ctx context.Context, l spec.Service, label, path string, job spec.ServiceJob) (spec.ServiceJob, int) {
	if !job.Installed || job.Path == path {
		return job, 0
	}
	if code := notAnAgents(label); code != 0 {
		return job, code
	}
	con.Change("unload %s  loaded from %s: one Engine per user", label, ui.Name(job.Path))
	if err := l.Remove(ctx, label); err != nil {
		return job, ui.Die("could not boot out %s: %v", label, err)
	}
	return spec.ServiceJob{}, 0
}

// notAnAgents is 0 where a person runs the command, and the refusal where an
// agent's session does (SKEIN_AGENT is set in every session skein starts):
// loading, unloading or running the shared Engine again takes every fleet's
// hooks down while it does, so only a person does it.
func notAnAgents(label string) int {
	who := os.Getenv("SKEIN_AGENT") //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
	if who == "" {
		return 0
	}
	return ending.As(ending.Refused, ui.End(ui.Refused(label+" was not changed: "+who+" is an agent, and only a person loads, unloads or runs the Engine again: "+names.Tool+" engine restart, from a terminal outside any agent session")))
}

// runDisabled runs a unit a person turned off at login, as setup needs the
// Engine now. One that differs from this shell's is installed and
// turned off again, so an upgrade does not start the old program.
func runDisabled(ctx context.Context, d paths.Dirs, path string, unit spec.ServiceUnit, job spec.ServiceJob) int {
	l, label := launchd(), unit.Label
	con.Info("%s", con.Note(label+" does not start at login, and is left so"))
	differs := job.Path != path || !l.UnitHolds(path, l.Unit(unit))
	held := heldOff(d) // on macOS what runs is left alone, its file gone
	if job.PID != 0 && (held || !differs) {
		return 0
	}
	if held && !job.Installed && EngineDoor != nil && EngineDoor(d.State).Up(ctx) == nil {
		return 0
	}
	if !differs {
		if code := notAnAgents(label); code != 0 {
			return code
		}
		if code := stopLoose(ctx, d, false); code != 0 {
			return code
		}
		con.Change("start %s  now", label)
		if err := l.Start(ctx, label); err != nil {
			return ui.Die("could not start %s: %v", label, err)
		}
		return 0
	}
	job, code := unloadElsewhere(ctx, l, label, path, job)
	if code != 0 {
		return code
	}
	con.Change("write %s  runs the Engine %s", ui.Name(path), engine.When(unit))
	if code := loadUnit(ctx, d, l, unit, job.PID != 0); code != 0 {
		return code
	}
	con.Change("disable %s  as it was", label)
	if err := l.Disable(ctx, label); err != nil {
		return ui.Die("could not turn %s off at login again: %v", label, err)
	}
	return 0
}

// loadUnit installs unit, so it runs now and at every login, stopping
// first an Engine that runs with no unit.
func loadUnit(ctx context.Context, d paths.Dirs, l spec.Service, unit spec.ServiceUnit, installed bool) int {
	if code := notAnAgents(unit.Label); code != 0 {
		return code
	}
	if code := stopLoose(ctx, d, installed); code != 0 {
		return code
	}
	con.Change("load %s  at login, and now", unit.Label)
	con.Info("%s", con.Note(loginItemLine()))
	if err := l.Install(ctx, unit); errors.Is(err, spec.ErrServiceSwitchedOff) {
		// The Engine runs without its unit, so this fails no one.
		con.Info("%s", con.Attn(fmt.Sprintf("%s is not loaded: %v. Where no Engine runs, %s engine start runs one.", unit.Label, err, names.Tool)))
	} else if err != nil {
		return ui.Die("could not load %s: %v", unit.Label, err)
	}
	return 0
}

// ensureEngine installs the Engine's unit where the host holds none or it
// changed, and runs it again when project's watch is stale, as after an
// upgrade: setup's, a person's. 0 when the Engine is installed and runs.
func ensureEngine(ctx context.Context, d paths.Dirs, project string) int {
	path, unit, err := engineUnit(d)
	if err != nil {
		return unitFailed(err)
	}
	l := launchd()
	label := unit.Label
	job, err := l.State(ctx, label)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v%s", label, err, noSession(err)))
	}
	if job.Installed && !job.Enabled || heldOff(d) {
		return runDisabled(ctx, d, path, unit, job)
	}
	job, code := unloadElsewhere(ctx, l, label, path, job)
	if code != 0 {
		return code
	}
	changed := false
	if !l.UnitHolds(path, l.Unit(unit)) {
		changed = true
		con.Change("write %s  runs the Engine %s", ui.Name(path), engine.When(unit))
		if job.Installed {
			con.Change("unload %s  its %s changed", label, unitWord())
		}
	}
	switch why := engine.Stale(job); {
	case !job.Installed || changed:
		return loadUnit(ctx, d, l, unit, job.Installed)
	case why != "":
		if code := notAnAgents(label); code != 0 {
			return code
		}
		con.Change("start %s  %s", label, why)
		mark := marksRestart(d.State)
		if err := l.Restart(ctx, label); err != nil {
			mark.notStopped() // none ran
			return ui.Die("could not run %s again: %v", label, err)
		}
	default:
		con.Info("%s", con.Note(fmt.Sprintf("%s is loaded and runs, unchanged: it starts %s's loop at its next reading of its list", label, project)))
	}
	return 0
}
