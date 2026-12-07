package cmd

// The watch units from before the Engine: one per project, dev.skein.<project>
// under launchd, skein-watch-<project>.service under systemd. setup, up
// --apply --watch and down each move their own project's: setup and up hand
// its fleet to the Engine and remove the unit, down removes it. A unit
// carried its own shell's environment, which the fleet's worker takes, so
// each fleet moves from its own shell.

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/host"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// moveOldUnits is setup's: the roster's own watch unit from before the
// Engine, its fleet handed to the Engine with this shell's environment, as
// up --apply --watch hands it, the unit removed and the Engine's unit
// installed. Another project's is said, with the line that moves it from
// that fleet's own shell. Each failure is said here; true when one was.
func moveOldUnits(ctx context.Context, d paths.Dirs, project, roster string) bool {
	if !launchdHere {
		return false
	}
	projects, err := engine.OldProjects(launchd(), viewLabel, host.Probe)
	if err != nil {
		con.Info("%s", con.Attn("the watch units from before the Engine could not be read: "+err.Error()))
		return true
	}
	for _, p := range projects {
		if p != project {
			con.Info("%s", con.Attn(oldLabel(p)+" is "+p+"'s own unit from before the Engine: "+
				names.Expand(names.Tool+" {up} --apply --watch")+" in that fleet's folder hands it to the Engine and removes it"))
		}
	}
	if !slices.Contains(projects, project) {
		return false
	}
	list, err := fleets(d)
	if err != nil {
		con.Info("%s", con.Attn(oldLabel(project)+" is left: "+err.Error()))
		return true
	}
	if handOver(ctx, list, spec.Fleet{Name: project, File: roster, Env: launchdEnv(d)}) != 0 || dropOldUnit(ctx, project) != 0 {
		return true
	}
	if con.DryRun() {
		con.Change("load %s  at login, and now: a worker for each fleet handed to it", launchd().EngineLabel())
		return false
	}
	return ensureEngine(ctx, d, project) != 0
}
