package roster_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

const underFleet = `
skein    = "0.1"
launcher = "tmux"
cap      = 1

[agents]
builder = { kind = "builder", repo = "me/acme" }
`

// The fleet's name is the key fleet. project, its name until 0.6, is refused
// on its line naming fleet, beside a fleet or without one, and so is a name
// or a value that is wrong.
//
// What it costs when this fails: a roster of before 0.6 is said to have no
// name, or is read under one beside the key that says it.
func TestTheOldProjectKeyIsRefused(t *testing.T) {
	t.Parallel()
	const gone = "skein.toml's project: now fleet"
	for name, c := range map[string]struct{ top, refused string }{
		"fleet":        {top: `fleet = "acme"`},
		"project":      {top: `project = "acme"`, refused: "skein.toml:1: " + gone},
		"Project":      {top: `Project = "acme"`, refused: "skein.toml:1: " + gone},
		"both":         {top: "fleet = \"acme\"\nproject = \"acme\"", refused: "skein.toml:2: " + gone},
		"project of 3": {top: `project = 3`, refused: "skein.toml:1: " + gone},
		"neither":      {top: "", refused: "fleet, the fleet's name, is not set"},
		"no name":      {top: `fleet = "Not A Name"`, refused: `skein.toml:1: fleet "Not A Name" is not a name`},
		"fleet of 3":   {top: `fleet = 3`, refused: "skein.toml:1: fleet"},
	} {
		f, err := rostertree.ParseRoster("skein.toml", []byte(c.top+underFleet))
		if c.refused != "" {
			if err == nil || !strings.Contains(err.Error(), c.refused) {
				t.Errorf("%s: refused with %v, want %q", name, err, c.refused)
			}
			continue
		}
		if err != nil || f.Project != "acme" || len(f.Unknown()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
