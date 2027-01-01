package cmd

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		fl.turns.Folders(ctx, nil)
	}()
	t.Cleanup(func() {
		cancel()
		<-ended
	})
	return fl, kept, asked, answer
}

// folderNamed is the folder of agent, one of fl's builders.
func folderNamed(t *testing.T, fl *crew, agent string, builders int) workFolder {
	t.Helper()
	for _, a := range downSince(t, fl, builders, time.Now()) {
		if a.Name == agent {
			return fl.folderOf(a)
		}
	}
	t.Fatalf("no agent %s", agent)
	return workFolder{}
}

// A round's rows are sent while git still reads a folder it left, and the
// work in the folders goes once git has answered for them, with no other
// round.
//
// What it costs when this fails: each round after a turn's end waits on about
// seven git programs a folder, and the fleet view with it, or unsaved work is
// shown a round late.
func TestARoundWaitsOnNoFolder(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	fl, kept, asked, answer := besideRounds(t, 2)
	fl.turns.readBeside([]workFolder{folderNamed(t, fl, "builder-0", 2), folderNamed(t, fl, "builder-1", 2)})
	if got := <-asked; got != "builder-0" {
		t.Fatalf("git is asked about %s first", got)
	}
	idle := spec.AgentShown{Agent: "builder-0", State: &spec.ShownState{State: "idle", Since: time.Now()}}
	if err := fl.turns.show(t.Context(), []spec.AgentShown{idle}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if sent := kept.taken(); len(sent) != 1 || len(sent[0]) != 1 || sent[0][0].State == nil || sent[0][0].Work != nil {
		t.Fatalf("while git reads, the round sent %+v, want builder-0's state", sent)
	}
	one, none := 1, 0
	answer <- spec.Worktree{Dirty: &one, Unpushed: &none}
	<-asked
	answer <- cleanFolder()
	sent := kept.awaitSent(1)
	if len(sent) != 1 || len(sent[0]) != 2 {
		t.Fatalf("the folders' work is sent as %+v, want one message of two agents", sent)
	}
	for _, a := range sent[0] {
		if want := map[string]int{"builder-0": 1}[a.Agent]; a.Work == nil || a.Work.Dirty == nil || *a.Work.Dirty != want {
			t.Errorf("%s's work is sent as %+v, want %d files not committed", a.Agent, a.Work, want)
		}
	}
}

// A folder read beside the rounds as its agent goes down is not sent over
// what the round that saw it down read since.
//
// What it costs when this fails: an agent that crashed with its work unsaved
// reads as clean, and stays down.
func TestAnOlderReadingIsNotSentOverADownAgents(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	fl, kept, asked, answer := besideRounds(t, 2)
	fl.turns.readBeside([]workFolder{folderNamed(t, fl, "builder-0", 2), folderNamed(t, fl, "builder-1", 2)})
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
	for _, m := range kept.awaitSent(1) {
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
