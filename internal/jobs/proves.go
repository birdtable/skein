package jobs

// Which tier a run proves of the tree it runs on: machine.toml's
// [jobs.<name>.proves].

import (
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/domain/roster"
)

// Proves is the tier a run of argv under j proves of the tree it runs on, ""
// for none: argv proves a tier only as one simple command (oneCommand) a
// pattern of the tier matches. Where two tiers match, the first by name.
func Proves(j roster.Job, argv []string) string {
	if len(j.Proves) == 0 {
		return ""
	}
	words := oneCommand(argv)
	if words == nil {
		return ""
	}
	for _, tier := range slices.Sorted(maps.Keys(j.Proves)) {
		if anyRule(j.Proves[tier], words) {
			return tier
		}
	}
	return ""
}
