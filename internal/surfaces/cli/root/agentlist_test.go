package root

import (
	"context"
	"strings"
	"testing"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/cli/cmd"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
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

// skein agent leaves room for the count line above its tree and for what picked
// the fleet under that: a tree that just fits beside them is whole, and in a
// terminal one line shorter a team is folded and the count line still shows.
//
// What it costs when this fails: the first line of the answer, the fleet and
// its counts, is off the top of the screen.
func TestTheTreeLeavesTheCountLineOnTheScreen(t *testing.T) { //nolint:paralleltest // serial: Execute reads the process's arguments and streams
	was := cmd.EngineReadings
	t.Cleanup(func() { cmd.EngineReadings = was })
	cmd.EngineReadings = func(string) cmd.ReadingRows { return spec.UnwiredReadings{} }
	// The roster's lag is git's answer within its deadline, and one that comes
	// late is a row more in that reading alone.
	stated := cmd.StatedRoster
	t.Cleanup(func() { cmd.StatedRoster = stated })
	cmd.StatedRoster = func(context.Context, paths.Dirs, *formation.Formation) (string, string) { return "", "" }
	file := fixtures.Roster("acme")
	t.Chdir(isolate.TempDir(t))
	const typed = 2 // the line typed and the prompt
	at := func(height int) (rows int, out string) {
		out = run(t, look.Terminal{Width: 200, Height: height}, []string{"agent", "--file", file})
		return strings.Count(out, "\n"), out
	}
	whole, out := at(0)
	// printed beside a later reading that differs from it
	first := out
	if !strings.HasPrefix(out, "acme ") || !strings.Contains(out, "picked by --file") {
		t.Fatalf("no count line over the tree, so the test proves nothing:\n%s", out)
	}
	if rows, out := at(whole + typed); rows != whole || strings.Contains(out, "agent --team") {
		t.Errorf("%d rows in a terminal that holds %d, want no team folded:\n%s\nthe first reading, %d rows:\n%s", rows, whole, out, whole, first)
	}
	if rows, out := at(whole + typed - 1); rows >= whole || !strings.Contains(out, "agent --team shop") {
		t.Errorf("%d rows in a terminal that holds %d, want shop folded:\n%s\nthe first reading, %d rows:\n%s", rows, whole-1, out, whole, first)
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
