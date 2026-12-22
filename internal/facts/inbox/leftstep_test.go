package inbox

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// Every write to an inbox is refused for a step that was left, and leaves
// the notes held and the agent's wake file as they were.
//
// What it costs when this fails: a round its fleet gave up on takes, moves
// or posts a note beside the next round, so a message is lost or told twice.
func TestNoInboxIsWrittenForAStepThatWasLeft(t *testing.T) {
	t.Parallel()
	d, at := paths.Dirs{State: isolate.TempDir(t)}, time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	held := Note{ID: "send-1", At: at, From: "hub", Text: "take #42", Ticket: "me/acme#42"}
	if err := Post(t.Context(), d, "acme", "left-1", held); err != nil {
		t.Fatal(err)
	}
	wake, err := Path(d, "acme", "left-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wake); err != nil {
		t.Fatal(err)
	}
	newer := held
	newer.ID = "send-2"
	left := leftstep.Context(t)
	for name, write := range map[string]func() error{
		"Post": func() error { return Post(left, d, "acme", "left-1", newer) },
		"Drop": func() error {
			return Drop(left, d, "acme", "left-1", spec.LetGo{IDs: []string{"send-1"}, At: at, Why: "x"})
		},
		"Take":  func() error { return TakeTo(left, d, "acme", "left-1", 1<<20) },
		"Nudge": func() error { return Nudge(left, d, "acme", "left-1") },
		"Kick":  func() error { return Kick(left, d, "acme", "left-1", at) },
		"Move":  func() error { _, err := Move(left, d, "acme", "left-1", "left-2"); return err },
		"Replace": func() error {
			_, err := Replace(left, d, "acme", "left-1", newer, at)
			return err
		},
		"KeepBody": func() error { _, err := KeepBody(left, d, "acme", "left-1", BodyID("x"), "x"); return err },
	} {
		if err := write(); !errors.Is(err, step.ErrLeft) {
			t.Errorf("%s for a step that was left: %v, want it refused", name, err)
		}
	}
	if n, _, err := Held(d, "acme", "left-1"); err != nil || len(n) != 1 || n[0].ID != "send-1" {
		t.Errorf("the notes held after: %+v %v, want send-1 alone", n, err)
	}
	if _, err := os.Stat(wake); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the wake file after: %v, want none written", err)
	}
}

// A note is posted though the context of the step that posts it has ended:
// it says what happened already, and only a step left behind writes none.
//
// What it costs when this fails: a round told to stop loses the note that
// says what it did.
func TestANoteIsPostedThoughItsStepIsEnding(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Post(ctx, d, "acme", "ending-1", Note{ID: "send-1", At: time.Now(), From: "hub", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if n, err := Pending(d, "acme", "ending-1"); err != nil || n != 1 {
		t.Errorf("%d notes held, %v, want the one posted", n, err)
	}
}

// A note a step posts waits as long as an Engine write may, though the
// program that runs the step also answers hooks: the Engine does both.
//
// What it costs when this fails: a round inside the Engine drops its notes
// on a loaded machine after a hook's short wait.
func TestAStepsNoteWaitsAsACommandsInAProgramThatAnswersHooks(t *testing.T) {
	t.Parallel()
	in := &given{}
	r := rowsOver(in)
	r.Hook = true
	before := time.Now()
	if err := step.Run(t.Context(), step.Limits{}, func(ctx context.Context) error {
		return r.Post(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme", "builder-2", Note{ID: "send-1", At: before, From: "hub", Text: "x"})
	}); err != nil {
		t.Fatal(err)
	}
	if len(in.by) != 1 || in.by[0].Before(before.Add(spec.EngineWriteWait)) {
		t.Errorf("the hold's deadline was %v, want %v after %v", in.by, spec.EngineWriteWait, before)
	}
}
