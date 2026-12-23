package main

// Each owned fleet's worker: its environment, its pauses, and the log a
// crash's trace goes to, in skein's state folder. What it runs is the
// fleet's loop (loops.go).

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
	// ended has before it is left behind.
	workerAgain = 10 * time.Second
	workerGrace = 30 * time.Second
	// fleetVar names the fleet whose worker runs, in the environment its loop
	// carries: skein's watch reads it to know the Engine runs it.
	fleetVar = "SKEIN_ENGINE_FLEET"
	// watchLog is a fleet's watch's own log, and crashLog where its worker's
	// panics go, each in the fleet's state folder.
	watchLog = "watch.log"
	crashLog = "watch.crash.log"
)

// beside is the skein program in the folder of exe, the path this program
// runs from, with exe's extension, as a release puts the two side by side.
func beside(exe string) string {
	return filepath.Join(filepath.Dir(exe), names.Tool+filepath.Ext(exe))
}

// workers is how each owned fleet's worker runs, but for its loop (looped):
// with skein's folders d, under environ, the program's own, with the fleet's
// own environment over it, each start and end told to say.
func workers(d paths.Dirs, environ []string, say func(format string, a ...any)) spec.Workers {
	return spec.Workers{
		Env:   func(f spec.Fleet) []string { return engine.WorkerEnv(environ, f, fleetVar) },
		Log:   func(f spec.Fleet) (string, error) { return filepath.Join(d.State, f.Name, crashLog), nil },
		Every: workersMost, Again: workerAgain, Grace: workerGrace,
		Say: say,
		Keeping: &spec.KeepingBook{Round: func(fleet string) (time.Time, error) { return worker.LastRound(d.State, fleet) },
			Measured: func(fleet string) (time.Time, error) {
				s, err := loop.Kept(d, fleet)
				return s.At, err
			}},
	}
}
