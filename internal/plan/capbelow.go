package plan

import (
	"fmt"
	"slices"
	"strings"

	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	formation "github.com/birdtable/skein/internal/domain/roster"
)

// CapBelow is plan's and doctor's fact when skein.toml's cap is below
// machine.toml's: the project starts no more than its own cap at once, and
// each team's share is of that cap, so a raised machine cap gives a team no
// seat. It names the seats each team's share gives at each cap. A lower
// project cap can be meant, so it is said as a fact, never refused. None
// when the machine sets no cap or the project's is not below it.
func CapBelow(f *formation.Formation, machineCap *int) []string {
	if f == nil || machineCap == nil || f.Cap <= 0 || f.Cap >= *machineCap {
		return nil
	}
	line := fmt.Sprintf("skein.toml's cap %d is below machine.toml's cap %d, so %s starts no more than %d at once and each team's share is of %d",
		f.Cap, *machineCap, f.Project, f.Cap, f.Cap)
	teams := make([]string, 0, len(f.Teams))
	for name := range f.Teams {
		teams = append(teams, name)
	}
	slices.Sort(teams)
	each := make([]string, 0, len(teams))
	for _, name := range teams {
		share := f.Teams[name].Share
		each = append(each, fmt.Sprintf("team %s's share %g gives room for %d at %d and %d at %d",
			name, share, guardcontract.Seats(share, f.Cap), f.Cap, guardcontract.Seats(share, *machineCap), *machineCap))
	}
	if len(each) > 0 {
		line += ": " + strings.Join(each, "; ")
	}
	return []string{line + "; if that is not meant, raise skein.toml's cap"}
}
