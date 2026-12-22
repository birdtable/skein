package cmd

// skein engine enable and disable: whether the Engine starts at login.
// Neither starts nor stops it now. On means the unit is enabled.

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// startsAtLogin is whether the Engine starts at login, and whether that
// could be read. A machine with no login service never does.
func startsAtLogin(ctx context.Context) (bool, error) {
	l := launchd()
	if !launchdHere || l == nil {
		return false, nil
	}
	job, err := l.State(ctx, l.EngineLabel())
	return job.Enabled, err
}

// atLoginLine is whether start at login is on, as skein engine says it.
func atLoginLine(ctx context.Context) string {
	switch on, err := startsAtLogin(ctx); {
	case err != nil:
		return "Start at login: not read: " + err.Error()
	case on:
		return "Start at login: on"
	}
	return "Start at login: off"
}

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
	word, verb := "off", names.Disable
	if on {
		word, verb = "on", names.Enable
	}
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("start at login was not changed: "+who+" is an agent, and only a person runs the Engine")))
	}
	l := launchd()
	if !launchdHere || l == nil {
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
	if job.Enabled == on {
		return ui.End(ui.Done("start at login is already " + word))
	}
	var unit spec.ServiceUnit
	if on {
		if _, unit, err = engineUnit(d); err != nil {
			return unitFailed(err)
		}
	}
	con.Change("%s %s  start at login %s; it starts and stops nothing now", verb, label, word)
	if !on && l.Manager() == spec.ManagerLaunchd {
		con.Info("%s", con.Note("on macOS this is not kept yet: after your next login, the next skein setup or skein up --watch turns start at login on again"))
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing changed", applyLine(names.Expand(names.Tool+" engine "+verb+" --apply"))))
	}
	if on {
		con.Info("%s", con.Note(loginItemLine()))
		err = l.Enable(ctx, unit)
	} else {
		err = l.Disable(ctx, label)
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("start at login was not changed: %v", err))
	}
	return ui.End(ui.Done("start at login is " + word))
}
