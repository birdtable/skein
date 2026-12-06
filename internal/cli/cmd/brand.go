package cmd

import (
	"strings"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/names"
)

// Brand is skein's name and mark, handed to go-console, which draws the
// banner and the wordmark (#3460): the root's, and the README pictures'.
// The mark is five geese flying in a V, in braille over four lines, as skein
// drew it before go-console: two geese in the dim note role, three in the
// action colour.
func Brand() look.Brand {
	return look.Brand{
		Name:     names.Tool,
		Mark:     strings.Join(geese, "\n"),
		MarkNote: "⠢⠊",
		MarkGap:  2,
		Row:      "agents that fly in formation",
	}
}

// geese is the mark, one row a line: five chevrons of five braille dots
// each. go-console paints a mark by its runes, so the three runes two geese
// share (⡨, ⠂ and ⡀) take the action colour; the shape is the one skein drew.
var geese = []string{ //nolint:gochecknoglobals // the mark's rows
	"⠢⡀ ⡀",
	"⠊  ⡨⠂ ⢄",
	"⡀  ⠢⡀ ⠔⠁",
	"⡨⠂ ⠊",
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
