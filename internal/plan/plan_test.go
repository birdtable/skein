package plan

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A lead that sent work to a queued agent waited, not polling,
// until a person said the agent was up. Its parent is told once, when the
// agent leaves the queue and starts; a start that never queued, an agent
// with no parent, and a refusal's end tell no one; a note that cannot be
// posted is logged and fails nothing.
//
// What it costs when this fails: a lead waits on an agent that started
// long ago, or is told again every round of the watch.
func TestAParentIsToldWhenItsQueuedAgentStarts(t *testing.T) {
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	type told struct{ to, about, text string }
	var got []told
	d := x.deps()
	d.Tell = func(_ context.Context, parent, agent, text string) error {
		got = append(got, told{parent, agent, text})
		return nil
	}
	d.LastQueued = map[string]string{"b1": "queued 1st: cap 4 reached", "b2": "queued 2nd: cap 4 reached", "b3": refusedMark + "claude's list is unread"}
	agents := []Agent{agent("b1", "builder", "", "hub", 0, 0), agent("b2", "builder", "", "", 1, 0),
		agent("b3", "builder", "", "hub", 2, 0), agent("b4", "builder", "", "hub", 3, 0)}
	p := Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "b1", Reason: "declared, not running"},
		{Do: Start, Agent: "b2"}, {Do: Start, Agent: "b3"}, {Do: Start, Agent: "b4"}}}
	Apply(ctx, p, agents, nil, d)
	if len(got) != 1 || got[0].to != "hub" || got[0].about != "b1" ||
		got[0].text != "b1 has started: it waited in the queue (queued 1st: cap 4 reached). Work you sent it is in its hands now." {
		t.Fatalf("told %+v, want hub told once of b1", got)
	}
	Apply(ctx, Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "b1"}}}, agents, nil, d)
	if len(got) != 1 {
		t.Errorf("a second round told again: %+v", got)
	}

	x = &applied{l: fakelauncher.New()}
	d = x.deps()
	d.LastQueued = map[string]string{"b1": "queued 1st: cap 4 reached"}
	d.Tell = func(_ context.Context, _, _, _ string) error { return errors.New("its inbox is not writable") }
	if res := Apply(ctx, Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "b1"}}}, agents, nil, d); len(res) != 1 || res[0].Err != "" {
		t.Errorf("a note that failed failed the start: %+v", res)
	}
	var logged bool
	for _, l := range x.lines {
		logged = logged || l.Action == ledger.FailedAction && strings.Contains(l.Reason, "telling hub it started: its inbox is not writable")
	}
	if !logged {
		t.Errorf("the failed note is not logged: %+v", x.lines)
	}
}

// posted is a spec.Inbox that keeps what is posted to it.
type posted struct {
	to    []string
	notes []spec.InboxNote
}

func (p *posted) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	p.to, p.notes = append(p.to, agent), append(p.notes, n)
	return nil
}

func (*posted) Pending(string, string, string) (int, error) { return 0, nil }

// InboxTell, the fleet's Tell, posts through the build's inbox: one note
// to the parent, from the agent, at the clock's time; with no inbox wired
// it is an error, which Apply logs.
func TestInboxTellPostsToTheParent(t *testing.T) {
	at := time.Date(2026, 11, 4, 3, 0, 0, 0, time.UTC)
	tell := InboxTell(paths.Dirs{State: t.TempDir()}, "acme", func() time.Time { return at })
	restore := spec.RegisterInbox(nil)
	if err := tell(t.Context(), "hub", "b1", "b1 has started"); err == nil {
		t.Error("with no inbox wired, the note was told as posted")
	}
	restore()
	in := &posted{}
	defer spec.RegisterInbox(in)()
	if err := tell(t.Context(), "hub", "b1", "b1 has started"); err != nil {
		t.Fatal(err)
	}
	if len(in.notes) != 1 || in.to[0] != "hub" || in.notes[0].From != "b1" || in.notes[0].Text != "b1 has started" || !in.notes[0].At.Equal(at) || in.notes[0].ID == "" {
		t.Errorf("posted %v %+v", in.to, in.notes)
	}
	// a second note of the same start in the same millisecond is a note of its own
	if err := tell(t.Context(), "hub", "b1", "b1 was resumed into a dialog"); err != nil || len(in.notes) != 2 || in.notes[1].ID == in.notes[0].ID {
		t.Errorf("two notes of one start share an id, so an inbox keeps one: %+v %v", in.notes, err)
	}
}
