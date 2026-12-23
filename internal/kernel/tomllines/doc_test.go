package tomllines

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A table says whether a header of its own opened it: a team's
// [teams.core.runs] does, and a table written inline, by a dotted key or only
// on the way to a deeper header does not.
//
// What it costs when this fails: a team's run logs under a header are read as
// if they were in the team's table, or an unknown table is told by half its
// path.
func TestADocKnowsTheTablesAHeaderOpened(t *testing.T) {
	t.Parallel()
	d, err := Doc("skein.toml", "project", []byte("a.b = 1\n[teams.core]\nruns = { repo = \"x/y\" }\n[teams.web.runs]\nrepo = \"x/y\"\n[[agent]]\nname = \"one\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		"a": false, "teams": false, "teams.core": true, "teams.core.runs": false, "teams.web": false, "teams.web.runs": true, "agent.0": true,
	} {
		v, ok := d.Lookup(path)
		if !ok || v.Kind != spec.ValueTable || v.Table.Header != want {
			t.Errorf("%s: header %v, want %v", path, ok && v.Table != nil && v.Table.Header, want)
		}
	}
	for path, want := range map[string]bool{"a": false, "teams": false, "teams.core": false, "teams.core.runs": true, "agent.0": false} {
		if v, _ := d.Lookup(path); v.Table == nil || v.Table.Inline != want {
			t.Errorf("%s: %+v, want inline %v", path, v.Table, want)
		}
	}
	if _, err := Doc("skein.toml", "project", []byte("cap = 1\ncap = 2\n")); err == nil || err.Error() != "skein.toml:2: key cap is already defined, and a key is set once" {
		t.Errorf("a syntax error: %v", err)
	}
}
