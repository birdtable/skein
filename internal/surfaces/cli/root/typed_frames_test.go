package root

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// Help's own words, over the lists that follow them, and a start with no name,
// are the page's typed frames.
//
// What it costs when this fails: help lists a fleet's verbs in another order
// than the page a person agreed to, or a start with no name says no way on.
func TestTheHelpAndANamelessStartAreThePages(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "")
	out, _, code := runStreams(t, names.Argv("help"))
	own, _, ok := strings.Cut(out, "USAGE")
	if code != 0 || !ok {
		t.Fatalf("help ends %d, and has a list of commands: %v\n%s", code, ok, out)
	}
	help := "$ skein help\n" + own
	pageframe.Same(t, "8.0", help)
	uitest.Golden(t, "frame-8.0-80", help)

	_, none, _ := runStreams(t, names.Argv(names.Start))
	_, empty, _ := runStreams(t, names.Argv(names.Start, ""))
	both := "$ skein agent start\n" + none + "\n$ skein agent start \"\"\n" + empty
	pageframe.Same(t, "8.7", both)
	uitest.Golden(t, "frame-8.7-80", both)
}

// A start names its agent to the count line, and a fleet start, which counts
// its fleet in its own first line, takes none; its preview and any other do.
//
// What it costs when this fails: a fleet start counts its fleet twice, or a
// start at the fleet's share doesn't say so first.
func TestTheFirstLineIsTheCommandsOwn(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	for _, c := range []struct {
		argv []string
		want cmd.RosterAsk
	}{
		{names.Argv(names.Start, "hub"), cmd.RosterAsk{Names: "hub", Starts: "hub"}},
		{names.Argv(names.Up), cmd.RosterAsk{Counts: true}},
		{names.Argv(names.Up, "-n"), cmd.RosterAsk{}},
		{names.Argv(names.Stop, "hub"), cmd.RosterAsk{}},
		{names.Argv(names.Show, "hub"), cmd.RosterAsk{Names: "hub"}},
	} {
		at, rest, err := newRoot("", "").Find(c.argv)
		if err != nil {
			t.Fatal(err)
		}
		if err := at.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		if got := firstLineOf(at, cmd.RosterAsk{}); got != c.want {
			t.Errorf("%v asks for %+v, want %+v", c.argv, got, c.want)
		}
	}
}
