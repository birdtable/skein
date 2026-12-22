package cmd

// skein engine enable and disable: whether the Engine starts at login.
// Neither starts nor stops it now. The write is setAtLogin's alone.

import (
	"context"
	"errors"
	"os"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// errNoAtLoginWrite is setAtLogin's answer while the service port can only
// install a unit that runs at once, and remove one by ending it.
var errNoAtLoginWrite = errors.New("this skein can't yet turn start at login on or off without starting or stopping the Engine")

// setAtLogin makes the Engine start at login, or not, and neither starts
// nor stops it.
func setAtLogin(context.Context, bool) error { return errNoAtLoginWrite }

// atLoginLine is whether start at login is on, as skein engine says it.
func atLoginLine(ctx context.Context) string {
	if unitInstalled(ctx) {
		return "Start at login: on"
	}
	return "Start at login: off"
}

// EngineEnable makes the Engine start at login.
func EngineEnable(ctx context.Context) int {
	return engineAtLogin(ctx, os.Getenv("SKEIN_AGENT"), true) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// EngineDisable makes the Engine not start at login.
func EngineDisable(ctx context.Context) int {
	return engineAtLogin(ctx, os.Getenv("SKEIN_AGENT"), false) //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
}

// engineAtLogin is EngineEnable where on, else EngineDisable, with who, the
// command's SKEIN_AGENT, read.
func engineAtLogin(ctx context.Context, who string, on bool) int {
	word := "off"
	if on {
		word = "on"
	}
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("start at login was not changed: "+who+" is an agent, and only a person runs the Engine")))
	}
	if unitInstalled(ctx) == on {
		return ui.End(ui.Done("start at login is already " + word))
	}
	// no plan and no Apply? while the write is not there to make
	if err := setAtLogin(ctx, on); err != nil {
		return ending.As(ending.Failed, ui.Die("start at login was not changed: %v", err))
	}
	return ui.End(ui.Done("start at login is " + word))
}
