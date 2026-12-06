package read

import (
	"strings"
	"testing"
)

// lanesRoster is a roster of three agents, [agents] and [[agent]] alike,
// with the lanes given.
func lanesRoster(lanes string) []byte {
	return []byte("project = \"acme\"\n\n[agents]\nhub = { kind = \"lead\" }\nbuilder-2 = { kind = \"builder\" }\n\n[[agent]]\nname = \"reviewer\"\nkind = \"reviewer\"\n\n[lanes]\n" + lanes)
}

// A lane naming two of the roster's agents is read with its line, and
// joins them; a lane that names an agent the roster lacks is refused whole,
// at its line, naming the nearest agent; so are a lane of one agent, one
// that names an agent twice and one that is no list. A roster without
// [lanes] has none.
//
// What it costs when this fails: a misspelt name opens a lane nobody meant,
// or a lane that was meant is silently dropped and two agents across teams
// cannot reach each other.
func TestLanes(t *testing.T) {
	t.Parallel()
	ls, finds, err := RosterLanes("skein.toml", lanesRoster("review = [\"builder-2\", \"reviewer\"]\n"))
	if err != nil || len(finds) != 0 || len(ls) != 1 || ls[0].Name != "review" || ls[0].At.Line != 12 || ls[0].At.Level != Project {
		t.Fatalf("a lane of two: %+v, %v, %v", ls, finds, err)
	}
	if !ls.Joins("builder-2", "reviewer") || !ls.Joins("reviewer", "builder-2") || ls.Joins("hub", "reviewer") || ls.Joins("reviewer", "reviewer") {
		t.Errorf("Joins is wrong for %+v", ls)
	}
	if ls, finds, err := RosterLanes("skein.toml", []byte("project = \"acme\"\n")); err != nil || len(finds) != 0 || ls != nil {
		t.Errorf("no [lanes]: %+v, %v, %v", ls, finds, err)
	}
	ls, finds, err = RosterLanes("skein.toml", lanesRoster("ok = [\"hub\", \"reviewer\"]\nreview = [\"reviewer\", \"builder-3\"]\n"))
	if err != nil || len(ls) != 1 || ls[0].Name != "ok" || len(finds) != 1 || finds[0].At.Line != 13 ||
		!strings.Contains(finds[0].Text, `"builder-3" is no agent on the roster`) || !strings.Contains(finds[0].Text, `did you mean "builder-2"`) {
		t.Errorf("a lane naming an unknown agent: %+v, %v, %v, want it refused at line 13, naming builder-2", ls, finds, err)
	}
	for _, bad := range []string{"solo = [\"hub\"]\n", "twice = [\"hub\", \"hub\"]\n", "flat = \"hub\"\n", "nums = [1, 2]\n"} {
		if ls, finds, err := RosterLanes("skein.toml", lanesRoster(bad)); err != nil || len(ls) != 0 || len(finds) != 1 || finds[0].At.Line != 12 {
			t.Errorf("%q: %+v, %v, %v, want it refused at line 12", bad, ls, finds, err)
		}
	}
	if ls, finds, err := RosterLanes("skein.toml", []byte("lanes = [\"hub\"]\n")); err != nil || ls != nil || len(finds) != 1 || finds[0].At.Line != 1 {
		t.Errorf("a [lanes] that is no table: %+v, %v, %v", ls, finds, err)
	}
}
