package main

// Each owned fleet's worker: the skein beside this program, as
// `skein engine worker --apply --roster <roster>`, its lines in the fleet's
// watch log and a crash's trace in its crash log, both in skein's state
// folder, as the Engine inside skein runs it.

import (
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// workersMost is the longest the workers go unmatched to the fleets
	// owned. A fleet owned, let go or given a worker by a Command wakes the
	// matching at once; this is for a wake that was lost, and for a listed
	// fleet that could not be owned, tried again.
	workersMost = time.Minute
	// workerAgain is how long a fleet's worker that ended waits to run
	// again, where the machine file is not read ([engine]
	// worker_restart_gap sets it), and workerGrace how long one being
	// ended has before the kill.
	workerAgain = 10 * time.Second
	workerGrace = 30 * time.Second
	// fleetVar names the fleet whose worker a process is, in its
	// environment: skein's watch reads it to know the Engine runs it.
	fleetVar = "SKEIN_ENGINE_FLEET"
	// watchLog is a fleet's watch's own log, and crashLog where its
	// worker's stdout and stderr go, each in the fleet's state folder.
	watchLog = "watch.log"
	crashLog = "watch.crash.log"
)

// beside is the skein program in the folder of exe, the path this program
// runs from, with exe's extension, as a release puts the two side by side.
func beside(exe string) string {
	return filepath.Join(filepath.Dir(exe), names.Tool+filepath.Ext(exe))
}

// workers is how each owned fleet's worker runs: program, with skein's
// folders d, under environ, the program's own, with the fleet's own
// environment over it, each start and end told to say.
func workers(d paths.Dirs, program string, environ []string, say func(format string, a ...any)) spec.Workers {
	return spec.Workers{
		Program: program,
		Args:    func(f spec.Fleet) []string { return engine.WorkerArgs(f, filepath.Join(d.State, f.Name, watchLog)) },
		Env:     func(f spec.Fleet) []string { return engine.WorkerEnv(environ, f, fleetVar) },
		Log:     func(f spec.Fleet) (string, error) { return filepath.Join(d.State, f.Name, crashLog), nil },
		Every:   workersMost, Again: workerAgain, Grace: workerGrace,
		Say: say,
		Keeping: &spec.KeepingBook{Round: func(fleet string) (time.Time, error) { return worker.LastRound(d.State, fleet) },
			Measured: func(fleet string) (time.Time, error) {
				s, err := loop.Kept(d, fleet)
				return s.At, err
			}},
	}
}
