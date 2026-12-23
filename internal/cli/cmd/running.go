package cmd

import (
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// runningLine is the one line a command that keeps running opens with, in
// place of the banner: the glyph in teal, skein in bold, the version dim, and
// where it is when the command knows (the view's address, a fleet's
// project). Only for a person at a terminal: nothing into a pipe or under
// --json or --quiet, and none with no place under a banner. No glyph for a screen reader or a terminal without Unicode.
func runningLine(where string) {
	t := con.Terminal()
	if con.JSON() || !t.Interactive || ui.Run.Quiet || where == "" && bannered.Load() == con {
		return
	}
	line := con.Bold(names.Tool) + " " + con.Note(thisBuild.Version)
	if t.Unicode && !con.Accessible() {
		line = con.Action(glyph) + " " + line
	}
	if where != "" {
		line += "   " + where
	}
	con.Log("%s", line)
}

// opening draws the running line with no place, and hands v on: for a
// command whose first line is the call that starts it (tui).
func opening[T any](v T) T {
	runningLine("")
	return v
}

// runningIf draws the running line with the fleet's project where on and the
// fleet opened, and hands both on: run --wait and wait.
func runningIf(on bool) func(*crew, int) (*crew, int) {
	return func(fl *crew, code int) (*crew, int) {
		if on && fl != nil {
			runningLine(fl.Roster.Project)
		}
		return fl, code
	}
}
