package plan

import (
	"math"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/formation"
)

// seatsOf is R4's share rule, as the CLI hands it in: floor(share × cap),
// and at least one.
func seatsOf(share float64, limit int) int {
	return max(1, int(math.Floor(share*float64(limit)+1e-9)))
}

// A project cap below the machine cap is said in plan and doctor as a fact,
// with the seats each team's share gives at each cap; a project cap at or
// above it, or a machine that sets none, says nothing.
//
// What it costs when this fails: the machine cap is raised, every team's
// share stays at the project cap's seats, and a queued agent waits with
// nothing pointing at the number one file over.
func TestAProjectCapBelowTheMachineCapIsSaid(t *testing.T) {
	t.Parallel()
	f := &formation.Formation{Project: "acme", Cap: 20, Teams: map[string]formation.Team{
		"ui": {Share: 0.35}, "core": {Share: 0.5},
	}}
	forty, twenty, ten := 40, 20, 10
	got := CapBelow(f, &forty, seatsOf)
	want := "skein.toml's cap 20 is below machine.toml's cap 40, so acme starts no more than 20 at once and each team's share is of 20: " +
		"team core's share 0.5 gives 10 seats at 20 and 20 at 40; team ui's share 0.35 gives 7 seats at 20 and 14 at 40; " +
		"if that is not meant, raise skein.toml's cap"
	if len(got) != 1 || got[0] != want {
		t.Errorf("CapBelow at 20 under 40 =\n%q\nwant\n%q", got, want)
	}
	for _, m := range []*int{nil, &twenty, &ten} {
		if got := CapBelow(f, m, seatsOf); len(got) != 0 {
			t.Errorf("CapBelow with machine cap %v = %q, want nothing", m, got)
		}
	}
	if got := CapBelow(&formation.Formation{Project: "acme", Cap: 2}, &forty, seatsOf); len(got) != 1 || strings.Contains(got[0], "team") {
		t.Errorf("CapBelow with no teams = %q, want the caps alone", got)
	}
}
