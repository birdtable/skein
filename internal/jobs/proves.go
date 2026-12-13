package jobs

// Which tier a run proves of the tree it runs on: machine.toml's
// [jobs.<name>.proves].

import (
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/machine"
)

// Proves is the tier a run of argv under j proves of the tree it runs on, ""
// for none. argv is read as a shell runs it (script) and proves a tier
// only as one simple command a pattern of the tier matches: a chain proves
// nothing, since a cd or a second command changes what ran. Where two tiers
// match, the first by name.
func Proves(j machine.Job, argv []string) string {
	if len(j.Proves) == 0 {
		return ""
	}
	parts, err := gate.Commands(script(argv))
	if err != nil || len(parts) != 1 {
		return ""
	}
	for _, tier := range slices.Sorted(maps.Keys(j.Proves)) {
		for _, p := range j.Proves[tier] {
			if Rule(p, parts[0]) {
				return tier
			}
		}
	}
	return ""
}
