package root

import (
	"strings"
	"testing"

	look "github.com/birdtable/go-console/ui"
)

// skein agent --all-fleets is every fleet, so a flag beside it that names one,
// or a part of one, is refused and names both; and --team takes a name.
//
// What it costs when this fails: a person who asks for two things at once is
// shown one of them, and is not told which.
func TestAllFleetsBesideAFlagOfOneFleetIsRefused(t *testing.T) { //nolint:paralleltest // serial: Execute reads the process's arguments and streams
	for want, args := range map[string][]string{
		"--all-fleets is every fleet and --team is of one": {"agent", "--all-fleets", "--team", "core"},
		"--all-fleets is every fleet and --file is of one": {"agent", "--all-fleets", "--file", "skein.toml"},
		"--team takes a team's name":                       {"agent", "--team", ""},
	} {
		if out := run(t, look.Terminal{}, args); !strings.Contains(out, want) {
			t.Errorf("skein %s does not say %q:\n%s", strings.Join(args, " "), want, out)
		}
	}
}
