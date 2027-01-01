package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// besideRounds is a worker's fleet of n builders whose folders are read
// beside its rounds: what its rows are sent, each folder git is asked about,
// and git's answer, which it waits for.
func besideRounds(t *testing.T, n int) (fl *crew, kept *keptShown, asked chan string, answer chan spec.Worktree) {
	t.Helper()
	p := newProject(t, heldFleet(n))
	kept = &keptShown{}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return kept })
	asked, answer = make(chan string), make(chan spec.Worktree)
	swap(t, &gitRead, func(ctx context.Context, dir string) (spec.Worktree, error) {
		select {
		case asked <- filepath.Base(dir):
		case <-ctx.Done():
			return spec.Worktree{}, ctx.Err()
		}
		select {
		case w := <-answer:
			return w, nil
		case <-ctx.Done():
			return spec.Worktree{}, ctx.Err()
		}
	})
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	ctx, cancel := context.WithCancel(t.Context())
	ended, turns := make(chan struct{}), fl.turns
	go func() {
		defer close(ended)
		turns.Folders(ctx, nil)
	}()
	t.Cleanup(func() {
		cancel()
		<-ended
	})
	return fl, kept, asked, answer
}

// folderNamed is the folder of agent, one of fl's builders.
func folderNamed(t *testing.T, fl *crew, agent string) workFolder {
	t.Helper()
	for _, a := range downSince(t, fl, len(fl.Roster.Agents), time.Now()) {
		if a.Name == agent {
			return fl.folderOf(a)
		}
	}
	t.Fatalf("no agent %s", agent)
	return workFolder{}
}

// A round ends while git still reads a folder it left. Its rows and the work
// in its folders go in one message once git has answered, with no other round;
// a round that leaves no folder sends the rows still waiting with its own, and
// one whose turn began since as working.
//
// What it costs when this fails: each round after a turn's end waits on about
// seven git programs a folder; or the fleet view says an agent is idle that
// works, or lags until some later round.
func TestARoundWaitsOnNoFolder(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	fl, kept, asked, answer := besideRounds(t, 2)
	first, second := folderNamed(t, fl, "builder-0"), folderNamed(t, fl, "builder-1")
	began := time.Now()
	round := func(from time.Time, folders []workFolder, agents ...string) {
		t.Helper()
		var told []spec.AgentShown
		for _, a := range agents {
			told = append(told, spec.AgentShown{Agent: a, State: &spec.ShownState{State: "idle", Since: began.Add(-time.Hour)}})
		}
		if err := fl.turns.show(t.Context(), told, folders, from); err != nil {
			t.Fatal(err)
		}
	}
	says := func(what string, sent [][]spec.AgentShown, want ...string) {
		t.Helper()
		var got []string
		for _, m := range sent {
			for _, a := range m {
				line := a.Agent
				if a.State != nil {
					line += " " + a.State.State
				}
				if a.Work != nil && a.Work.Dirty != nil {
					line += fmt.Sprintf(" %d dirty", *a.Work.Dirty)
				}
				got = append(got, line)
			}
		}
		slices.Sort(got)
		if len(sent) != 1 || !slices.Equal(got, want) {
			t.Fatalf("%s: %d messages, %q, want one of %q", what, len(sent), got, want)
		}
	}
	one, none := 1, 0
	round(began, []workFolder{first, second}, "builder-0", "builder-1")
	<-asked
	if sent := kept.taken(); len(sent) != 0 {
		t.Fatalf("while git reads, the round sent %+v", sent)
	}
	answer <- spec.Worktree{Dirty: &one, Unpushed: &none}
	<-asked
	answer <- cleanFolder()
	says("git answered", kept.awaitSent(), "builder-0 idle 1 dirty", "builder-1 idle 0 dirty")

	fl.turns.rows = &agentrows.Shown{Rows: kept, Project: "acme"} // one that sent nothing yet
	round(began, []workFolder{first}, "builder-0")
	<-asked
	fl.turns.heard(turn("builder-0", spec.SpoolTurnStart), began.Add(time.Second))
	round(began.Add(2*time.Second), nil, "builder-1")
	says("a round that leaves no folder", kept.taken(), "builder-0 working", "builder-1 idle")
	answer <- cleanFolder()
	says("git answered after that round", kept.awaitSent(), "builder-0 0 dirty")
}

// A folder read beside the rounds as its agent goes down is not sent over
// what the round that saw it down read since.
//
// What it costs when this fails: an agent that crashed with its work unsaved
// reads as clean, and stays down.
func TestAnOlderReadingIsNotSentOverADownAgents(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	fl, kept, asked, answer := besideRounds(t, 2)
	if err := fl.turns.show(t.Context(), nil, []workFolder{folderNamed(t, fl, "builder-0"), folderNamed(t, fl, "builder-1")}, time.Now()); err != nil {
		t.Fatal(err)
	}
	<-asked // builder-0's folder, as it was before the crash
	one, none := 1, 0
	beside := gitRead
	gitRead = func(context.Context, string) (spec.Worktree, error) { // swap put its own back at the test's end
		return spec.Worktree{Dirty: &one, Unpushed: &none}, nil
	}
	work := fl.downWork(t.Context(), []loop.Down{downSince(t, fl, 2, time.Now())[0]})
	gitRead = beside
	if w := work["builder-0"]; w == nil || w.Dirty == nil || *w.Dirty != 1 {
		t.Fatalf("the round read builder-0's work as %+v", w)
	}
	answer <- cleanFolder()
	<-asked
	answer <- cleanFolder()
	var told []string
	for _, m := range kept.awaitSent() {
		for _, a := range m {
			told = append(told, a.Agent)
			if a.Agent == "builder-0" && (a.Work == nil || *a.Work.Dirty != 1) {
				t.Errorf("builder-0's work is sent as %+v, want what the round read", a.Work)
			}
		}
	}
	if got := strings.Join(told, " "); !strings.Contains(got, "builder-1") {
		t.Errorf("sent the work of %q, want builder-1's in it", got)
	}
}
