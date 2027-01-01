package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	speccontract "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// paneRounds gives status the rows of the fleet of file under d. Each call of
// what it returns is one round: the fleet read as the worker reads it, its
// panes from the test's launcher, its rows sent as the worker sends them, and
// the round's end kept.
func paneRounds(t *testing.T, d paths.Dirs, file string) func() {
	t.Helper()
	kept := &speccontract.Kept{}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return kept })
	return func() {
		t.Helper()
		fl, code := openFleet(d, file)
		if fl == nil {
			t.Fatalf("the round's fleet: exit %d", code)
		}
		from := time.Now()
		fl.turns = newBegunTurns(d.State, fl.Roster.Project)
		fl.read(t.Context())
		fl.showRound(t.Context(), from)
		fl.turns.readWaiting(t.Context())
		if err := worker.Finished(d.State, fl.Roster.Project, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

// status takes each pane from its row and asks the launcher nothing: a pane
// that ended is running until a round has read it, and gone after, with its
// exit, however long ago that round was. One that was running is unknown once
// the rounds stopped, as is every pane where skein-engine does not answer; a
// launcher that did not answer the round is named with its own error.
//
// What it costs when this fails: every status on the machine asks the
// launcher about each agent at a dialog, 1.7 s each on a loaded Mac, or an
// agent that died after the Engine went down reads as waiting on a person.
func TestStatusReadsPanesFromTheirRows(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment (t.Setenv) and swaps the package's waits
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	for _, a := range []string{"hub", "builder"} {
		p.worktree(t, a)
	}
	dryRun(t, false)
	for _, a := range []string{"hub", "builder"} {
		if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: a}) }); code != 0 {
			t.Fatalf("start %s: exit %d\n%s", a, code, out)
		}
	}
	swap(t, &untrusted, func(context.Context, paths.Dirs, string) string { return "" })
	swap(t, &bootGrace, 0)
	d := envDirs(t)
	round := paneRounds(t, d, p.file)
	is := func(when string, want map[string]contract.State, why string) {
		t.Helper()
		before := slices.Clone(p.fake.Calls)
		r, code := ReadStatus(context.Background(), d, p.file)
		if code != 0 {
			t.Fatalf("%s: status: exit %d", when, code)
		}
		if asked := p.fake.Calls[len(before):]; len(asked) != 0 {
			t.Errorf("%s: status asked the launcher %q", when, asked)
		}
		for _, a := range r.Agents {
			if a.State != string(want[a.Name]) || a.State == string(contract.Unknown) && !strings.Contains(a.Why, why) {
				t.Errorf("%s: %s reads %s (%s), want %s (%s)", when, a.Name, a.State, a.Why, want[a.Name], why)
			}
		}
	}
	unknown := map[string]contract.State{"hub": contract.Unknown, "builder": contract.Unknown}
	atDialog := map[string]contract.State{"hub": contract.WaitingOnYou, "builder": contract.WaitingOnYou}
	builderGone := map[string]contract.State{"hub": contract.WaitingOnYou, "builder": contract.StoppedUnexpectedly}

	is("before any round", unknown, "no round has read its pane in this run")
	round()
	is("after a round", atDialog, "")
	p.fake.Exit("acme", "builder", 1)
	is("an exit no round has read", atDialog, "")
	round()
	is("the round after the exit", builderGone, "")
	if err := worker.Finished(d.State, "acme", time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	is("an hour with no round", map[string]contract.State{"hub": contract.Unknown, "builder": contract.StoppedUnexpectedly}, "no round has ended since")
	p.fake.Fail = map[string]error{"listall": errors.New("the server refused")}
	round()
	is("a round whose launcher did not answer", unknown, "the launcher could not say: the server refused")
	swap(t, &EngineShown, func(string) spec.ShownAgents { return &speccontract.Kept{Down: spec.ErrEngineDown} })
	is("skein-engine down", unknown, "its stored row does not say")
}
