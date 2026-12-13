package machine

// A job's proves: the tiers its runs prove of the tree they ran on.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// tierWord is a tier's name as skein proven --tier takes it: one word.
var tierWord = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// checkProves is what is wrong with job name's proves: a tier that is not one
// word, one that names no command, and a command that is not a Bash(...) rule.
func checkProves(name string, proves map[string][]string) []error {
	var errs []error
	for _, tier := range slices.Sorted(maps.Keys(proves)) {
		rules := proves[tier]
		switch {
		case !tierWord.MatchString(tier):
			errs = append(errs, fmt.Errorf("jobs.%s.proves: %q is not a tier's name: one word of letters, digits, '.', '_' or '-'", name, tier))
		case len(rules) == 0:
			errs = append(errs, fmt.Errorf("jobs.%s.proves.%s names no command, so no run proves it", name, tier))
		}
		for _, r := range rules {
			if err := bashRule(r); err != nil {
				errs = append(errs, fmt.Errorf("jobs.%s.proves.%s: %w", name, tier, err))
			}
		}
	}
	return errs
}
