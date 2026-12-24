package edges

import (
	"reflect"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// Every method of the launcher's, git's write's, hatch's, the forge's and the
// notifier's edges that is not named here as a read is refused for a step that was
// left, and nothing underneath is called nor recorded. A method added later
// is held to it until it is named a read.
//
// What it costs when this fails: a round its fleet gave up on starts an
// agent, closes one or writes its clone after the next round has begun.
func TestNoWrittenEdgeActsForAStepThatWasLeft(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	recorded := 0
	r := &Recorder{Append: func(event.Event) error { recorded++; return nil }}
	inner, asked := &fakeLauncher{}, []string{}
	l, err := WrapLauncher(r, inner)
	if err != nil {
		t.Fatal(err)
	}
	push := &stubNotifier{routes: []spec.Route{{Kind: "topic", Addr: "https://ntfy.example.com/acme"}}}
	for _, e := range []struct {
		of     any
		reads  []string
		writes int // that the walk below found them
	}{
		{l, []string{"Capabilities", "List", "ListAll", "Name", "Open", "Outside", "State", "Unwrap"}, 6},
		{&gitWriteEdge{g: stubGitWrite{asked: &asked}, r: r}, []string{"Flipped", "Unwrap"}, 7},
		{&armerEdge{r: r}, []string{"Armed"}, 1}, // with no armer under it, a call is a nil's panic
		{wrappedForge{rec: r}, []string{"Checks", "DefaultBranch", "HostedProof", "Protection", "Pulls", "Reviews", "Run", "RunList", "RunLog", "Runs", "State", "States"}, 1},
		{notifier{Notifier: push, rec: r}, []string{"Name", "Routes"}, 1},
	} {
		var writes []string
		for m := range reflect.TypeOf(e.of).Methods() {
			if !slices.Contains(e.reads, m.Name) {
				writes = append(writes, m.Name)
			}
		}
		if len(writes) != e.writes {
			t.Errorf("%T has the writes %v, want %d: name a new read above, or count the new write", e.of, writes, e.writes)
		}
		leftstep.Refused(t, e.of, writes...)
	}
	if len(inner.calls)+len(asked)+push.calls+recorded != 0 {
		t.Errorf("a step that was left reached the launcher %v, git %v and the push channel %d times, with %d edges recorded; want none", inner.calls, asked, push.calls, recorded)
	}
	if _, err := l.List(leftstep.Context(t), "acme"); err != nil || len(inner.calls) != 1 {
		t.Errorf("a read for it: %v, %v; want it made", err, inner.calls)
	}
}
