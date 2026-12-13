package jobs

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/machine"
)

// Named is the job of all that name names, for a run of argv: an error, as
// skein job says it, for a name machine.toml does not hold, naming the ones it
// does, and for no command.
func Named(all map[string]machine.Job, name string, argv []string) (machine.Job, error) {
	j, ok := all[name]
	switch {
	case !ok:
		have := slices.Sorted(maps.Keys(all))
		return machine.Job{}, fmt.Errorf("machine.toml has no [jobs.%s]; it has %s", name, cmp.Or(strings.Join(have, ", "), "none"))
	case len(argv) == 0:
		return machine.Job{}, fmt.Errorf("give the command after --: skein job %s -- ./run-tests", name)
	}
	return j, nil
}
