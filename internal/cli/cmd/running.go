package cmd

import "github.com/birdtable/skein/internal/kernel/names"

// glyph is skein's mark in one cell: three geese, the braille dots of
// U+2815. It stands before the version in the banner and opens the line
// of a command that keeps running.
const glyph = "⠕"

// tagline is the line beside the wordmark's top row.
const tagline = "agents that fly in formation"

// runningLine is the one line a command that keeps running opens with, in
// place of the banner: the glyph in teal, skein in bold, the version dim, and
// where it is when the command knows (the view's address, a fleet's
// project). Only for a person at a terminal: nothing into a pipe or under
// --json. No glyph for a screen reader or a terminal without Unicode.
func runningLine(where string) {
	t := con.Terminal()
	if con.JSON() || !t.Interactive {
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

// runningAt draws the running line with the view's address, once its scope
// is read and refused nothing, and hands both on.
func runningAt(at viewAt, code int) (viewAt, int) {
	if code == 0 {
		runningLine(at.where)
	}
	return at, code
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
