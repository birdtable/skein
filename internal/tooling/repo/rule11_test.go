package repo

// Hard rule 11 (7.7): no tracked file names a private machine, person or
// project (R7). private_test.go holds it over the tree through hatch names;
// this row plants a name.

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/r7names"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 11, Name: "no tracked file names a private name", Holds: rule11Holds, Planted: rule11Planted})
}

// rule11Holds is hatch names' findings over the tracked files, the one scan
// the private test reads too.
func rule11Holds(t *testing.T) []string {
	out, code := scanTree(t)
	if code == 0 {
		return nil
	}
	return []string{strings.TrimSpace(out)}
}

// rule11Planted is the findings over one planted line naming a made-up word.
func rule11Planted(t *testing.T) []string {
	t.Helper()
	list := r7names.Lines([]r7names.Name{{Words: []string{plant("zz~host")}}})
	out, code := hatchNames(t, root(t), list, plant("Runs on zz~host, the server at home."), "--stdin")
	if code == 0 {
		return nil
	}
	return []string{strings.TrimSpace(out)}
}
