package rostertree

import (
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// Depth is how many levels of agents hang below a name: the operator's
// roster below is hub, a lead under it and a builder under the lead, three
// deep, and a leaf has none below it. check says it as the roster's shape.
func TestDepthCountsTheLevelsBelowAName(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 3\n[agents]\n"+
		"hub = { kind = \"lead\", repo = \"acme/hq\" }\n"+
		"lead = { kind = \"lead\", reports_to = \"hub\", repo = \"acme/hq\" }\n"+
		"builder-2 = { kind = \"builder\", reports_to = \"lead\", repo = \"acme/hq\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{domainroster.Operator: 3, "hub": 2, "lead": 1, "builder-2": 0} {
		if got := f.Depth(name); got != want {
			t.Errorf("Depth(%q) = %d, want %d", name, got, want)
		}
	}
}
