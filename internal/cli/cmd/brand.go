package cmd

import (
	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/names"
)

// glyph is skein's mark in one cell: three geese, the braille dots of
// U+2815. It stands before the version in the banner and opens the line
// of a command that keeps running.
const glyph = "⠕"

// tagline is the line beside the wordmark's top row.
const tagline = "agents that fly in formation"

// Brand is skein's name, handed to go-console, which draws the banner and
// the wordmark (#3460): the root's, and the README pictures'. The banner is
// the block letters alone, with no mark beside them: the tagline beside
// their top row and the glyph and the version beside the bottom one.
func Brand() look.Brand {
	return look.Brand{
		Name: names.Tool,
		Beside: func(version string) [2]string {
			return [2]string{tagline, glyph + " " + version}
		},
	}
}

// Arrive draws the banner once a run, where the session paints and is wide
// enough, and says whether one is on the screen. Never for a screen reader
// (ACCESSIBLE, --accessible): it would read the braille and the block letters
// a cell at a time, and go-console draws its banner there (G-129), so the
// caller prints its plain heading instead.
func Arrive(version string) bool {
	if con.Accessible() {
		return false
	}
	return con.Arrive(Brand(), version)
}

// runningLine is the one line a command that keeps running opens with, in
// place of the banner: the glyph in teal, skein in bold, the version dim, and
// where it is when the command knows (the view's address, a watch's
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
