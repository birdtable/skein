package cmd

// skein engine enable and disable: whether the Engine starts at login.
// Neither starts nor stops it now. On means the unit is enabled.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// loginService is what starts a unit at login here, nil on a machine with no
// login service skein drives.
func loginService() spec.Service {
	if l := launchd(); loginServiceHere && l != nil {
		return l
	}
	return nil
}

// startsAtLogin is whether the Engine starts at login, and whether that
// could be read. A machine with no login service never does.
func startsAtLogin(ctx context.Context) (bool, error) {
	l := loginService()
	if l == nil {
		return false, nil
	}
	job, err := l.State(ctx, l.EngineLabel())
	return job.Enabled, err
}

// offFile is where a disable is kept on macOS, which removes the unit's
// file with it: setup and up run with the Engine down, so it is a file and
// not the Engine's row.
func offFile(d paths.Dirs) string { return filepath.Join(d.State, "engine-start-at-login-off") }

// heldOff is whether a person turned start at login off where only skein's
// file says so.
func heldOff(d paths.Dirs) bool {
	if l := launchd(); l == nil || l.Manager() != spec.ManagerLaunchd {
		return false
	}
	_, err := os.Stat(offFile(d))
	return !errors.Is(err, fs.ErrNotExist) // one that can't be read is not turned back on
}

// keepOff writes the file heldOff reads, or with on removes it.
func keepOff(d paths.Dirs, on bool) error {
	if on {
		if err := os.Remove(offFile(d)); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(d.State, 0o700); err != nil {
		return err
	}
	return write.File(offFile(d), []byte("skein engine disable\n"), write.Mode(0o600))
}

// readAtLogin puts the start-at-login setting in got, or says it is unread.
func readAtLogin(ctx context.Context, got *engine.Looked) {
	on, err := startsAtLogin(ctx)
	if err != nil {
		got.Unread = append(got.Unread, "start at login: "+err.Error())
		return
	}
	got.AtLogin = &on
}

// atLoginLine is whether start at login is on, as skein engine says it.
func atLoginLine(ctx context.Context) string {
	switch on, err := startsAtLogin(ctx); {
	case err != nil:
		return "Start at login: not read: " + err.Error()
	case on:
		return "Start at login: on"
	}
	return loginOff
}

// loginOff is atLoginLine's where it is off.
const loginOff = "Start at login: off"

// EngineEnable makes the Engine start at login.
func EngineEnable(ctx context.Context, d paths.Dirs) int {
	return engineAtLogin(ctx, d, os.Getenv("SKEIN_AGENT"), true) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// EngineDisable makes the Engine not start at login.
func EngineDisable(ctx context.Context, d paths.Dirs) int {
	return engineAtLogin(ctx, d, os.Getenv("SKEIN_AGENT"), false) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// engineAtLogin is EngineEnable where on, else EngineDisable, with who, the
// command's SKEIN_AGENT, read.
func engineAtLogin(ctx context.Context, d paths.Dirs, who string, on bool) int {
	word, verb := "off", names.Last(names.EngineDisable)
	if on {
		word, verb = "on", names.Last(names.EngineEnable)
	}
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("start at login was not changed: "+who+" is an agent, and only a person runs the Engine")))
	}
	l := loginService()
	if l == nil {
		if !on {
			return ui.End(ui.Done("start at login is already off"))
		}
		return ending.As(ending.Refused, ui.End(ui.Refused("start at login was not changed: skein drives no login service on this system, and the Engine starts when something needs it")))
	}
	label := l.EngineLabel()
	job, err := l.State(ctx, label)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read whether %s starts at login: %v%s", label, err, noSession()))
	}
	// a disable with no unit is still kept, so up and setup install none at login
	unkept := l.Manager() == spec.ManagerLaunchd && heldOff(d) == on
	if job.Enabled == on && !unkept {
		return ui.End(ui.Done("start at login is already " + word))
	}
	var unit spec.ServiceUnit
	if on {
		if _, unit, err = engineUnit(d); err != nil {
			return unitFailed(err)
		}
	}
	con.Change("%s %s  start at login %s; it starts and stops nothing now", verb, label, word)
	if con.DryRun() {
		return dryRan("nothing changed")
	}
	if on {
		con.Info("%s", con.Note(loginItemLine()))
		err = l.Enable(ctx, unit)
	} else {
		err = l.Disable(ctx, label)
	}
	if err == nil && l.Manager() == spec.ManagerLaunchd {
		err = keepOff(d, on)
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("start at login was not changed: %v", err))
	}
	return ui.End(ui.Done("start at login is " + word))
}
