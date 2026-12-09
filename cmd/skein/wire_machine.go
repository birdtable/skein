package main

// The host probe's user lookup: the one place skein asks the OS for the
// user, for doctor and the watch to name a host fault (#3606). And the
// screen, for the hook's GUI guard (#3592). And the machine now, for the
// view, whose reader imports none of this.

import (
	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/view/read"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.UserLookup = machine.UserLookup
	cmd.WSLConf = machine.ReadWSLConf
	hook.ReadScreen = machine.Screen
	read.Wired.Machine = machine.Read // the view's figures of this machine
}
