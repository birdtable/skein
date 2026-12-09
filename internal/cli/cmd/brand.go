package cmd

import (
	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/names"
)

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
