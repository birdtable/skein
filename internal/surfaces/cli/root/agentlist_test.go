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

// skein agent --plain is one line an agent, for a script, so the count line a
// person reads first is not above them; without --plain it is.
//
// What it costs when this fails: a script that reads a line an agent reads the
// fleet's counts as an agent.
func TestThePlainListOfAgentsHasNoCountLine(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		"agent --plain": true, "agent list --plain": true, "agent list --json": true,
		"agent": false, "agent list": false, "fleet show --plain": false,
	} {
		c, rest, err := newRoot("", "").Find(strings.Fields(line))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		if got := forProgram(c); got != want {
			t.Errorf("skein %s is read by a program: %v, want %v", line, got, want)
		}
	}
}
