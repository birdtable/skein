package cmd

// The watch's host in a person's words: launchd on macOS, systemd's
// user manager on Linux, each through the one Service.

import (
	"os"
	goruntime "runtime"

	"github.com/birdtable/skein/internal/kernel/names"
)

// systemdHere is whether the watch's host here is systemd's user manager.
var systemdHere = goruntime.GOOS == "linux" //nolint:gochecknoglobals,forbidigo // the machine's login service, which a test swaps

// watchUnitVar names the unit in the environment its systemd unit gives
// it: launchd names a job's label to its process, systemd does not.
const watchUnitVar = "SKEIN_WATCH_UNIT"

// underService is whether this process is project's watch as the login
// service runs it: the Engine's worker for it (engineFleetVar), or its own
// unit from before the Engine, named in XPC_SERVICE_NAME or watchUnitVar,
// which loading again from inside would boot out.
func underService(project string) bool {
	label := oldLabel(project)
	return project != "" && os.Getenv(engineFleetVar) == project || //nolint:forbidigo // what the Engine or the login service told this process
		os.Getenv("XPC_SERVICE_NAME") == label || os.Getenv(watchUnitVar) == label //nolint:forbidigo // as above
}

// hostName is the watch's host, as a person reads it.
func hostName() string {
	if systemdHere {
		return "systemd"
	}
	return "launchd"
}

// watchUnitName is what --apply writes for the watch, as a person reads it.
func watchUnitName() string {
	if systemdHere {
		return "systemd user unit"
	}
	return "launchd agent"
}

// unitWord is the host's word for the watch's unit file.
func unitWord() string {
	if systemdHere {
		return "unit"
	}
	return "plist"
}

// noSession is the one step after the host could not be read on Linux:
// with no systemd user session, as in a container or a bare login, the
// watch can't be a login service. "" on macOS.
func noSession() string {
	if !systemdHere {
		return ""
	}
	return "; with no systemd user session (a container, a bare login) the watch can't be a login service: log in to a session that runs systemd, or keep the watch in a terminal with " +
		names.Expand(names.Tool+" {up} --apply --watch --foreground")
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
