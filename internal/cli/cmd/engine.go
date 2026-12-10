package cmd

// The Engine, one per user on a machine: the one login unit runs
// skein-engine, beside this skein, never from PATH, which runs a worker for
// each fleet it owns. Each worker is that fleet's rounds, skein engine
// worker --apply --fleet on its roster (EngineWorker), in a process of its
// own, so a fault in one fleet's ends no other's; the Engine runs it again
// after a pause while the fleet is listed, and the service manager brings
// the Engine itself back after a crash.

import (
	"context"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Engine is the Engine's list of fleets, as cmd/skein wires it.
var Engine spec.Engine //nolint:gochecknoglobals // the binary's wiring, as Service

// engineFleetVar names the fleet whose worker a process is, in the
// environment the Engine gives it: underService reads it.
const engineFleetVar = "SKEIN_ENGINE_FLEET"

// fleets is the list of fleets handed to the Engine in d's state folder.
func fleets(d paths.Dirs) (spec.FleetList, error) {
	if Engine.List == nil {
		return nil, fmt.Errorf("this binary has no Engine wired in")
	}
	if d.State == "" {
		return nil, fmt.Errorf("skein's state folder is not known, where the Engine keeps its list of fleets")
	}
	return Engine.List(d.State), nil
}

// configHomeLine says which runtime config home the fleet's worker, handed
// env, runs with. The Engine outlives the shell that handed the fleet over, so a
// shell on another config home is said where the fleet is handed, never
// passed on unseen (#206).
func configHomeLine(env map[string]string) string {
	if v := env[spec.ConfigDirVar]; v != "" {
		return "the fleet's worker runs with " + spec.ConfigDirVar + "=" + v
	}
	return "the fleet's worker runs with the default config home"
}

// ensureEngine installs the Engine's unit where the host holds none or it
// changed, and runs it again when project's watch is stale, as after an
// upgrade. keep leaves an Engine that runs as it is, saying so where its unit
// differs: up's, which any shell may run; setup's is a person's and moves it.
// 0 when the Engine is installed and runs.
func ensureEngine(ctx context.Context, d paths.Dirs, project string, keep bool) int {
	path, unit, err := engineUnit(d)
	if err != nil {
		return unitFailed(err)
	}
	l := launchd()
	label := unit.Label
	job, err := l.State(ctx, label)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read whether %s is loaded: %v%s", label, err, noSession()))
	}
	if keep && leftRunning(l, label, path, unit, job) {
		return 0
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
		if code := notAnAgents(label); code != 0 {
			return code
		}
		if code := stopLoose(ctx, d, job.Installed); code != 0 {
			return code
		}
		con.Change("load %s  at login, and now", label)
		con.Info("%s", con.Note(loginItemLine()))
		if err := l.Install(ctx, unit); err != nil {
			return ui.Die("could not load %s: %v", label, err)
		}
	case why != "":
		if code := notAnAgents(label); code != 0 {
			return code
		}
		con.Change("kickstart %s  %s", label, why)
		if err := l.Restart(ctx, label); err != nil {
			return ui.Die("could not run %s again: %v", label, err)
		}
	default:
		con.Info("%s", con.Note(fmt.Sprintf("%s is loaded and runs, unchanged: it starts %s's worker at its next reading of its list", label, project)))
	}
	return 0
}

// handOver lists f with the Engine, said with the config home its watch
// runs with, where it is not listed so already. 0 when it is listed.
func handOver(ctx context.Context, list spec.FleetList, f spec.Fleet, ready func() error) int {
	listed, err := engine.ListedOnceReady(ctx, list, f, con.DryRun(), ready)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not hand %s to the Engine: %v", f.Name, err))
	}
	if listed {
		return 0
	}
	con.Change("hand %s to the Engine  its worker runs %s's watch, and again if it dies", f.Name, f.Name)
	con.Info("%s", con.Note(configHomeLine(f.Env)))
	if con.DryRun() {
		return 0
	}
	if _, err := list.Hand(ctx, f); err != nil {
		return ui.Die("could not hand %s to the Engine: %v", f.Name, err)
	}
	return 0
}

// notAnAgents is 0 where a person runs the command, and the refusal where an
// agent's session does (SKEIN_AGENT is set in every session skein starts):
// loading, unloading or running the shared Engine again takes every fleet's
// hooks down while it does, so only a person does it (#4843).
func notAnAgents(label string) int {
	who := os.Getenv("SKEIN_AGENT") //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
	if who == "" {
		return 0
	}
	return ending.As(ending.Refused, ui.End(ui.Refused(label+" was not changed: "+who+" is an agent, and only a person loads, unloads or runs the Engine again: "+names.Tool+" engine restart, from a terminal outside any agent session")))
}

// leftRunning is whether an Engine that runs is left as it is though its unit
// differs from the one this shell would write: it serves every fleet's hooks,
// and this shell's PATH and git folder are no reason to take it down. It says
// so, and that skein engine restart, a person's, loads the new one (#4843).
func leftRunning(l spec.Service, label, path string, unit spec.ServiceUnit, job spec.ServiceJob) bool {
	if !job.Installed || job.PID == 0 || (job.Path == path && l.UnitHolds(path, l.Unit(unit))) {
		return false
	}
	con.Info("%s", con.Attn(fmt.Sprintf("%s runs, and the unit this shell would write for it differs from the one the host holds: left as it is, so no fleet goes down; %s loads the new one", label, names.Tool+" engine restart")))
	return true
}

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
