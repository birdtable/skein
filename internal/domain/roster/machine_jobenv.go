package roster

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// envErrors are what is wrong with job name's env table: a name that is
// not one a process's environment can hold, the cores or the slot skein job
// sets itself, or a ${ with no } to end the name it reads. A name of the run's
// temp folder is no error: skein job ignores it and says so (jobs.IgnoredEnv).
func envErrors(name string, env map[string]string) []error {
	var errs []error
	for _, k := range slices.Sorted(maps.Keys(env)) {
		switch {
		case k == "" || strings.ContainsAny(k, "=\x00 "):
			errs = append(errs, fmt.Errorf("jobs.%s.env: %q is not a name a variable can have", name, k))
		case k == spec.EnvCores || k == spec.EnvJob: // skein job's own
			errs = append(errs, fmt.Errorf("jobs.%s.env: %s is set by skein job for each run, and the table cannot set it", name, k))
		}
		if v := env[k]; strings.Contains(v, "${") && !strings.Contains(v[strings.LastIndex(v, "${"):], "}") {
			errs = append(errs, fmt.Errorf("jobs.%s.env.%s: %q opens ${ with no } to end the name", name, k, v))
		}
	}
	return errs
}
