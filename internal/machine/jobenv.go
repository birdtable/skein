package machine

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// setByJob are the names a [jobs.<name>] env table cannot set: skein job
// sets them for the run itself, SKEIN_CORES from cores and TMPDIR to the
// run's own folder.
var setByJob = []string{spec.EnvCores, "TMPDIR"}

// envErrors are what is wrong with job name's env table: a name that is
// not one a process's environment can hold, one skein job sets itself,
// or a ${ with no } to end the name it reads.
func envErrors(name string, env map[string]string) []error {
	var errs []error
	for _, k := range slices.Sorted(maps.Keys(env)) {
		switch {
		case k == "" || strings.ContainsAny(k, "=\x00 "):
			errs = append(errs, fmt.Errorf("jobs.%s.env: %q is not a name a variable can have", name, k))
		case slices.Contains(setByJob, k):
			errs = append(errs, fmt.Errorf("jobs.%s.env: %s is set by skein job for each run, and the table cannot set it", name, k))
		}
		if v := env[k]; strings.Contains(v, "${") && !strings.Contains(v[strings.LastIndex(v, "${"):], "}") {
			errs = append(errs, fmt.Errorf("jobs.%s.env.%s: %q opens ${ with no } to end the name", name, k, v))
		}
	}
	return errs
}
