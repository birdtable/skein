package repo

import (
	"regexp"
	"strings"
	"testing"
)

// fuzzFloor is the fewest Fuzz targets the tree may hold (#894). A PR that adds
// a target raises it to the new count, and nothing lowers it. A count above it
// is green: two PRs that each add one merge without a red.
const fuzzFloor = 30

// fuzzFunc is a target's line, as go test finds one.
var fuzzFunc = regexp.MustCompile(`(?m)^func Fuzz[A-Za-z0-9_]*\(`)

// The count of Fuzz targets only goes up (#894, G-635). task fuzz runs every
// target hatch finds over ./..., so a target the tree holds is a target run.
//
// What it costs when this fails: a move renames a package or drops a file, and a
// parser of Claude's records or a config file loses its fuzzing with every gate
// green.
func TestTheFuzzTargetsOnlyGrow(t *testing.T) {
	t.Parallel()
	n := 0
	for p, f := range repoTree(t) {
		if strings.HasSuffix(p, "_test.go") {
			n += len(fuzzFunc.FindAllIndex(f.Data, -1))
		}
	}
	if n < fuzzFloor {
		t.Errorf("%d Fuzz targets, fewer than the %d the tree held: a parser lost its target", n, fuzzFloor)
	}
}
