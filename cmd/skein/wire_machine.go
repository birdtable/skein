package main

// The host probe's user lookup: the one place skein asks the OS for the
// user, for doctor and the watch to name a host fault. And the
// screen, for the hook's GUI guard. And the machine now, for the
// view, whose reader imports none of this.

import (
	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/view/read"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.UserLookup = machine.UserLookup
	cmd.WSLConf = machine.ReadWSLConf
	cmd.RoomLocker = edges.WrapLocker(machine.Files{}, recorder) // the machine's turn on its room, a start's launch under it
	hook.ReadScreen = machine.Screen
	read.Wired.Machine = machine.Read // the view's figures of this machine
}
