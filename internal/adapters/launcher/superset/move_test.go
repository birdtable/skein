package superset

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/layout"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// threeInClone starts builder-2, e2e and hub in clone and closes the first
// two, so hub runs and the others are idle, then gives every agent session.
func threeInClone(t *testing.T) (*Launcher, string, []string, map[string]spec.Handle) {
	t.Helper()
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	agents := []string{"builder-2", "e2e", "hub"}
	hs := map[string]spec.Handle{}
	for _, a := range agents {
		h, err := s.Start(ctx, "acme", a, cmdFor(a))
		if err != nil {
			t.Fatal(err)
		}
		hs[a] = h
	}
	for _, a := range agents[:2] {
		if err := s.Close(ctx, hs[a], time.Second); err != nil {
			t.Fatal(err)
		}
	}
	s.Layout = func(string) string { return layout.Session }
	return s, dir, agents, hs
}

// The move against the fake: three agents in clone, two idle and
// one running, whose layout is now session. Moves names all three, the running
// one as live; Move archives the idle two's workspaces at once, and
// refuses the running one, which moves at its next start; each start then
// makes its workspace in session.
//
// What it costs when this fails: a fleet keeps its old layout after its
// config changes, or a move archives the workspace of an agent that runs.
// Moving back, the layout clone again, is the same move.
func TestSupersetMovesAnIdleAgentNowAndARunningOneAtItsNextStart(t *testing.T) {
	s, dir, agents, hs := threeInClone(t)
	ctx := context.Background()
	moves, err := s.Moves(ctx, "acme", agents)
	if err != nil || len(moves) != 3 {
		t.Fatalf("moves: %v %+v", err, moves)
	}
	for _, m := range moves {
		if m.From != "clone" || m.To != layout.Session || m.Key != hs[m.Agent].Key || m.Live != (m.Agent == "hub") || m.Launcher != "superset" {
			t.Errorf("move %+v", m)
		}
		err := s.Move(ctx, "acme", m)
		if (m.Agent == "hub") != errors.Is(err, spec.ErrKept) || (m.Agent != "hub" && err != nil) {
			t.Errorf("%s's move: %v", m.Agent, err)
		}
	}
	c := calledSuperset(t, dir)
	if strings.Count(c, "workspaces archive") != 2 || !strings.Contains(c, "archive "+hs["builder-2"].Key) || !strings.Contains(c, "archive "+hs["e2e"].Key) {
		t.Errorf("the idle archives:\n%s", c)
	}
	if left, _ := s.Moves(ctx, "acme", agents); len(left) != 1 || left[0].Agent != "hub" {
		t.Errorf("left to move: %+v", left)
	}
	b, err := s.Start(ctx, "acme", "builder-2", cmdFor("builder-2"))
	if rec, _ := s.readRecord("acme", "builder-2"); err != nil || b.Key == hs["builder-2"].Key || rec.layoutName() != layout.Session {
		t.Fatalf("builder-2's start: %v %+v %+v", err, b, rec)
	}
	if err := s.Close(ctx, hs["hub"], time.Second); err != nil {
		t.Fatal(err)
	}
	if h, err := s.Start(ctx, "acme", "hub", cmdFor("hub")); err != nil || h.Key == hs["hub"].Key {
		t.Fatalf("hub's next start: %v %+v", err, h)
	}
	if !strings.Contains(calledSuperset(t, dir), "workspaces archive "+hs["hub"].Key) {
		t.Error("hub's old workspace was not archived at its next start")
	}
	if left, _ := s.Moves(ctx, "acme", agents); len(left) != 0 {
		t.Errorf("after the starts: %+v", left)
	}

	// Moving back is the same move: e2e, moved to session above, its layout
	// clone again, is named and moved as the first move was. Without it, a
	// layout tried and found wanting can't be undone without making
	// workspaces by hand.
	h, err := s.Start(ctx, "acme", "e2e", cmdFor("e2e"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	s.Layout = nil
	back, err := s.Moves(ctx, "acme", []string{"e2e"})
	if err != nil || len(back) != 1 || back[0].From != layout.Session || back[0].To != layout.Clone {
		t.Fatalf("back: %v %+v", err, back)
	}
	if err := s.Move(ctx, "acme", back[0]); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(calledSuperset(t, dir), "workspaces archive "+h.Key) {
		t.Error("the move back archived nothing")
	}
}
