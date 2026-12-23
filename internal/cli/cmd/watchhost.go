package cmd

// The Engine's host in a person's words: launchd on macOS, systemd's
// user manager on Linux, each through the one Service.

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// systemdHere is whether the Engine's host here is systemd's user manager
// (UseService), which the managed file's path is read from (floorSystem).
var systemdHere bool //nolint:gochecknoglobals // the machine's login service, which a test swaps

// serviceWays is how the Engine's host here works (UseService).
var serviceWays spec.ServiceWays //nolint:gochecknoglobals // the machine's login service, which a test swaps

// watchUnitVar names the unit in the environment its systemd unit gives
// it: launchd names a job's label to its process, systemd does not.
const watchUnitVar = "SKEIN_WATCH_UNIT"

// underService is whether the work ctx carries is project's watch as the
// Engine runs it: its worker for the fleet (engineFleetVar, in the
// environment ctx carries, else the process's), which loading again from
// inside would boot out. Work that carries none in a process of several
// fleets is no fleet's worker.
func underService(ctx context.Context, project string) bool {
	e, err := environ.From(ctx)
	return err == nil && project != "" && e.Get(engineFleetVar) == project
}

// unitWord is the host's word for the Engine's unit file.
func unitWord() string { return serviceWays.UnitWord }

// noSession is the one step after the host could not be read where a login
// may have none, as on Linux in a container or a bare login: the watch can't
// be a login service there. "" on macOS.
func noSession() string {
	if serviceWays.NoSession == "" {
		return ""
	}
	return serviceWays.NoSession + engineLine()
}

// loginItemLine is what the Engine cannot do as a user's unit, which skein
// runs it as, never root (R6): start before a login. A person's step in it is
// said and never run, nor anything as root.
func loginItemLine() string {
	who := os.Getenv("USER") //nolint:forbidigo // the login name for the person's own step, which skein never runs
	if who == "" {
		who = "$USER"
	}
	return serviceWays.AtLogin(who)
}
