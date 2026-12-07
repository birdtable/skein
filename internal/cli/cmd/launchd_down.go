package cmd

import (
	"context"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/host"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// UserLookup is the OS's lookup of the user with an id, "" when it answers:
// the host probe's, which cmd/skein registers and a test makes fail.
var UserLookup func(uid int) string //nolint:gochecknoglobals // registry: cmd/skein registers it and a test makes it fail

// hostFaults are the machine's own faults now, for doctor (#3606).
func hostFaults(ctx context.Context) []string {
	var svc spec.Service
	if launchdHere && !systemdHere { // the probe is launchd's
		svc = launchd()
	}
	return host.Faults(ctx, os.Getuid(), UserLookup, svc) //nolint:forbidigo // launchd names a user's domain by this id
}

// hostFindings are hostFaults as the watch's round tells them: once to the
// operator, until they clear.
func hostFindings(ctx context.Context) []watch.Finding {
	var out []watch.Finding
	for _, f := range hostFaults(ctx) {
		out = append(out, watch.HostFinding(f))
	}
	return out
}

// endWait is how long down waits for a watch it terminated to let its lock
// go.
const endWait = 10 * time.Second

// byLock is whether down stops project's watch by its lock: where launchd
// refused it, err, what it was doing, and a watch holds the lock (#3606,
// 30 Nov). It says so, and names the pid it stops.
func byLock(d paths.Dirs, project, what string, err error) bool {
	if err == nil {
		return false
	}
	held, running := watching(d, project)
	if !running {
		ui.Warn("%s: %v; %s refused, and no watch holds %s's lock", what, err, hostName(), project)
		return false
	}
	ui.Warn("%s: %v; %s refused, so the watch is stopped by its lock", what, err, hostName())
	con.Change("stop pid %d  the watch holding %s's lock ends; the agents run on", held.PID, project)
	return true
}

// downEnd is down's last step and word. By its lock, the watch is ended by
// the pid its lock names (plan.EndWatch), on which it ends with 0, so
// launchd's KeepAlive leaves it ended; launchd lists the job until it
// answers again or the machine restarts.
func downEnd(d paths.Dirs, project string, lock bool) int {
	back := names.Expand(names.Tool+" {up} --apply --watch") + " brings it back"
	if !lock {
		return ui.End(ui.Done(project + "'s watch is down; " + back))
	}
	path, err := projectFile(d, project, "watch.lock")
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not tell where %s's watch lock is: %v", project, err))
	}
	if _, _, err := plan.EndWatch(path, endWait); err != nil {
		return ui.Die("could not stop the watch by its lock: %v", err)
	}
	return ui.End(ui.Done(project + "'s watch is down by its lock; " + hostName() + " may list " + oldLabel(project) + " until it answers again or the machine restarts, and " + back))
}
