package cmd

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/names"
)

// A status from the Engine's reading says of an agent what holds it and which
// notes wait for it as they are now, not as the round that built the reading
// found them: an agent left off since says that nobody asked for it, a note
// held since is listed, and one delivered since is not.
//
// What it costs when this fails: a person starts one agent and is not told why
// the others are off; or is told a note still waits that its agent has read.
func TestAKeptStatusSaysTheHoldsAndNotesOfNow(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReadings, the inbox's wiring and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	t.Cleanup(derived.Register())
	t.Cleanup(inbox.Register())
	readings := &keptReadings{}
	swap(t, &EngineReadings, func(string) ReadingRows { return readings })
	dryRun(t, false)
	d, ctx := envDirs(t), context.Background()
	post := func(id string) {
		t.Helper()
		if err := inbox.Post(ctx, d, "acme", "builder", inbox.Note{ID: id, At: fleetNow(), From: "hub", Text: "read the ticket"}); err != nil {
			t.Fatal(err)
		}
	}
	note := func(when string) string {
		t.Helper()
		r, line, code := readStatusKept(ctx, d, p.file)
		if code != 0 || r.Reading == nil || len(r.Agents) != 1 {
			t.Fatalf("%s: status took no reading of the Engine's: exit %d, %v, %d agents", when, code, line, len(r.Agents))
		}
		return r.Agents[0].Note
	}

	post("send-1")
	var worker atomic.Bool
	keptRound(t, p, &worker)
	if got := note("after the round"); strings.Count(got, "send-1") != 1 {
		t.Fatalf("a note the round found held: %q, want it once", got)
	}

	take := func() {
		t.Helper()
		_, mark, err := inbox.Held(d, "acme", "builder")
		if err != nil {
			t.Fatal(err)
		}
		if err := inbox.TakeTo(ctx, d, "acme", "builder", mark); err != nil {
			t.Fatal(err)
		}
	}
	take()
	if got := note("after its one note was delivered"); strings.Contains(got, "send-1") || strings.Contains(got, "waiting") {
		t.Errorf("a note delivered since the round still waits: %q", got)
	}
	post("send-2")
	if got := note("after another was held"); strings.Count(got, "send-2 from hub") != 1 || strings.Count(got, "1 note waiting") != 1 {
		t.Errorf("a note held since the round: %q, want it listed once and counted once", got)
	}
	if err := holdsOf(d, "acme").HoldNotAsked(ctx, []string{"builder"}, names.VerbStart, fleetNow()); err != nil {
		t.Fatal(err)
	}
	says(t, "the agent's note", note("after it was left off"), "nobody asked for this one", "send-2 from hub")
}
