package ledger

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// seededBook is the Engine's book over f, wired for the test, with chain's
// lines in it as this machine's, and a state folder no index of this
// process has read: a command's process, fresh.
func seededBook(t *testing.T, f *fakeEngine, chain []Line) paths.Dirs {
	t.Helper()
	for _, l := range chain {
		l.Schema, l.Project, l.Machine = Schema, "acme", "box"
		f.lines = append(f.lines, l)
	}
	e, _ := engineBook(f)
	was := wired.Load()
	Use(e)
	t.Cleanup(func() { wired.Store(was) })
	return paths.Dirs{State: isolate.TempDir(t)}
}

// stateOf is the state an index fed lines hands on, through JSON as a
// kept world carries it.
func stateOf(t *testing.T, lines []Line) IndexState {
	t.Helper()
	x := &Index{agents: map[string]*folds{}}
	fed(t, x, lines)
	s, ok := x.State()
	if !ok {
		t.Fatal("an index that read the chain hands on no state")
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back IndexState
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	return back
}

// A command's process starts its index from the state the Engine's worker
// kept, and its first read of the ledger asks only from that state's line
// on: never the whole chain, and its index answers every reader as the
// walks over the whole chain do.
//
// What it costs when this fails: each send, up and start asks skein-engine
// for the fleet's whole history, twice while its own replay runs, so its
// cost grows with every day the fleet keeps (e2e's budget run: send and up
// 6.5 times from 1 to 21 days).
func TestASeededIndexAsksOnlyPastItsLine(t *testing.T) { //nolint:paralleltest // serial: it wires the binary's Book
	chain := chainOf(2_000, 4, "a")
	f := &fakeEngine{}
	d := seededBook(t, f, chain)
	s := stateOf(t, chain[:1_900])
	if !IndexOf(d, "acme").Seed(s) {
		t.Fatal("a fresh index took no state")
	}
	got := TakeNow(d, "acme")
	x, folded := got.Folds()
	if got.Err != nil || !folded || got.Lines != nil || got.Total != len(chain) {
		t.Fatalf("the first read after the seed: folded %v, %d lines held, %d in all, %v", folded, len(got.Lines), got.Total, got.Err)
	}
	if slices.Contains(f.asked, 0) || len(f.asked) != 1 {
		t.Errorf("the reads asked past %v, want one ask past the seed's line, none of the whole chain", f.asked)
	}
	answersAsWalks(t, x, chain, "seeded at 1,900 of 2,000")
}

// A state is taken only by an index that has read nothing, and one of
// another chain, as after a restore, answers nothing: the first read finds
// its line is not the chain's and reads the chain whole, as an index never
// seeded does.
//
// What it costs when this fails: a command plans from a worker's index of
// a chain the database no longer holds, or drops the lines its own index
// read for an older state.
func TestAStateOfAnotherChainIsReadWhole(t *testing.T) { //nolint:paralleltest // serial: it wires the binary's Book
	chain := chainOf(600, 5, "b")
	f := &fakeEngine{}
	d := seededBook(t, f, chain)
	x := IndexOf(d, "acme")
	if !x.Seed(stateOf(t, chainOf(500, 6, "a"))) {
		t.Fatal("a fresh index took no state")
	}
	if x.Seed(stateOf(t, chain[:400])) {
		t.Error("an index that holds a state took another")
	}
	got := TakeNow(d, "acme")
	if _, folded := got.Folds(); got.Err != nil || folded || len(got.Lines) != len(chain) {
		t.Fatalf("the read after another chain's seed: folded %v, %d lines, %v; want the whole chain walked", folded, len(got.Lines), got.Err)
	}
	if !slices.Contains(f.asked, 0) {
		t.Errorf("the reads asked past %v: none read the chain whole", f.asked)
	}
	<-x.Replayed()
	again := TakeNow(d, "acme")
	y, folded := again.Folds()
	if !folded {
		t.Fatal("the index does not answer once it replayed the chain")
	}
	answersAsWalks(t, y, chain, "after another chain's seed")
	if (&Index{agents: map[string]*folds{}}).Seed(IndexState{}) {
		t.Error("an index took a state that stands at no line")
	}
}
