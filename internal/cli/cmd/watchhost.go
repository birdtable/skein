package cmd

// The Engine's host in a person's words: launchd on macOS, systemd's
// user manager on Linux, each through the one Service.

import (
	"context"
	"errors"
	"os"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// systemdHere is whether the Engine's host here is systemd's user manager (UseService).
var systemdHere bool //nolint:gochecknoglobals // the machine's login service, which a test swaps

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
func unitWord() string {
	if systemdHere {
		return "unit"
	}
	return "plist"
}

// unitJob is the Engine's unit as l holds it. Where no login service runs for
// this account no unit does either: the zero job, and none says why. One that
// could not be asked is an error, since it may run the Engine already.
func unitJob(ctx context.Context, l spec.Service) (job spec.ServiceJob, none string, err error) {
	job, err = l.State(ctx, l.EngineLabel())
	if errors.Is(err, spec.ErrNoLoginService) {
		return spec.ServiceJob{}, err.Error(), nil
	}
	return job, "", err
}

// noSession is a person's step after the host could not be read, for err. A
// login service that may be there is not this shell's to ask, as after su. On
// Linux, with no systemd user session, as in a container or a bare login, the
// Engine can't be a login service. "" for any other failure, and on macOS.
func noSession(err error) string {
	if errors.Is(err, spec.ErrLoginServiceUnread) {
		return "; this account may have a login service that this shell can't reach, as after su: sign in to the account itself, then run it again"
	}
	if !systemdHere || !errors.Is(err, spec.ErrNoLoginService) {
		return ""
	}
	return "; with no systemd user session (a container, a bare login) the Engine can't be a login service: log in to a session that runs systemd, or run it in a terminal with " +
		engineLine()
}

// lingerLine is a person's step so a systemd user unit starts at boot:
// skein says it and never runs it, nor anything as root.
func lingerLine() string {
	who := os.Getenv("USER") //nolint:forbidigo // the login name for the person's own step, which skein never runs
	if who == "" {
		who = "$USER"
	}
	return "the Engine is a systemd user unit: it starts at your login, and at boot with nobody logged in only with lingering, which is off until you turn it on: loginctl enable-linger " + who
}

// loginItemLine is what the Engine cannot do as a user's unit, which skein
// runs it as, never root (R6): start before a login.
func loginItemLine() string {
	if systemdHere {
		return lingerLine()
	}
	return "the Engine is a login item: a reboot with nobody logged in leaves every fleet down until a login; " +
		"auto-login, or the Engine under a user that stays logged in, is the person's choice"
}
