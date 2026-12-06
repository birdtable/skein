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

// watchUnitVar names the watch's unit in the environment its systemd unit
// gives it: launchd names a job's label to its process, systemd does not.
const watchUnitVar = "SKEIN_WATCH_UNIT"

// underService is whether this process is project's watch as the login
// service runs it: launchd names a job's label in XPC_SERVICE_NAME, and
// skein's systemd unit names itself in watchUnitVar. An agent written
// before --foreground was on its line is one too, and loading it again
// from inside would boot out the process doing it.
func underService(project string) bool {
	label := watchLabel(project)
	return os.Getenv("XPC_SERVICE_NAME") == label || os.Getenv(watchUnitVar) == label //nolint:forbidigo // what the login service told this process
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

// lingerLine is the step a person takes so a systemd user unit outlives
// their login: skein says it and never runs it, nor anything as root.
func lingerLine(project string) string {
	who := os.Getenv("USER") //nolint:forbidigo // the login name for the person's own step, which skein never runs
	if who == "" {
		who = "$USER"
	}
	return project + "'s watch is a systemd user unit: it starts at your login, and runs on after you log out only with lingering, which is yours to turn on: loginctl enable-linger " + who
}

// loginItemLine is what a watch under launchd cannot do, said once where it
// is loaded and where doctor looks: skein runs as no root (R6), so
// the watch is a user agent, and a user agent starts at login.
func loginItemLine(project string) string {
	if systemdHere {
		return lingerLine(project)
	}
	return project + "'s watch is a login item: a reboot with nobody logged in leaves the fleet down until a login; " +
		"auto-login, or a watch under a user that stays logged in, is the person's choice"
}
