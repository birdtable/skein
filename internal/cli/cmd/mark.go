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

// wordmark is the block letters' two stops, left to right, on each ground:
// the one place they are written.
var wordmark = look.Gradient{ //nolint:gochecknoglobals // the mark's colours, read by Brand
	Dark:  [2]string{"#22d3ee", "#818cf8"},
	Light: [2]string{"#0e7490", "#4f46e5"},
}

// Brand is skein's name, handed to go-console, which draws the banner and
// the wordmark (#3460): the root's, and the README pictures'. The banner is
// the block letters alone, with no mark beside them: the tagline beside
// their top row and the glyph and the version beside the bottom one. The
// letters shade from teal to indigo where the terminal has 256 colours or
// more; go-console draws them in the action colour, teal, with sixteen.
func Brand() look.Brand {
	return look.Brand{
		Name: names.Tool,
		Beside: func(version string) [2]string {
			return [2]string{tagline, glyph + " " + version}
		},
		Gradient: &wordmark,
	}
}
