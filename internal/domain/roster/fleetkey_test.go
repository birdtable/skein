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

// The fleet's name is the key fleet, and project, its name until 0.6, still
// reads as it with one warning on its line. Both at once, or a name or a
// value that is wrong, is refused by the new key.
//
// What it costs when this fails: a roster of before 0.6 stops every command,
// or is read under a name its file does not hold.
func TestTheOldProjectKeyIsReadAsFleet(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ top, warns, refused string }{
		"fleet":             {top: `fleet = "acme"`},
		"project":           {top: `project = "acme"`, warns: "skein.toml's project: now fleet, refused from v0.7"},
		"Project":           {top: `Project = "acme"`, warns: "skein.toml's project: now fleet, refused from v0.7"},
		"both":              {top: "fleet = \"acme\"\nproject = \"acme\"", refused: "skein.toml:2: project and fleet are both set"},
		"neither":           {top: "", refused: "fleet, the fleet's name, is not set"},
		"a project unnamed": {top: `project = "Not A Name"`, refused: `skein.toml:1: fleet "Not A Name" is not a name`},
		"a project of 3":    {top: `project = 3`, refused: "skein.toml:1: fleet"},
	} {
		f, err := rostertree.ParseRoster("skein.toml", []byte(c.top+underFleet))
		if c.refused != "" {
			if err == nil || !strings.Contains(err.Error(), c.refused) {
				t.Errorf("%s: refused with %v, want %q", name, err, c.refused)
			}
			continue
		}
		if err != nil || f.Project != "acme" {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var said string
		for _, u := range f.Unknown() {
			said += u.Msg
			if u.Line != 1 {
				t.Errorf("%s: the warning is of line %d, want 1", name, u.Line)
			}
		}
		if said != c.warns {
			t.Errorf("%s: warns %q, want %q", name, said, c.warns)
		}
	}
}
