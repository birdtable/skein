package engineclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The client's ask for a fleet's span reaches the engine whole and its rows
// come back, every count with them; a session's transcript path stays in the
// engine, and a transcript the engine has no reader for is named unread, not
// a session that sent nothing. A fleet it does not own is ErrEngineNotOwned.
//
// What it costs when this fails: the report reads another span, loses a
// count on the way, or reads a session's unread messages as none sent.
func TestTheClientReadsAFleetsSpan(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(state), &rowsKeeper{rows: map[string]spec.AgentState{}})
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	c := AtSocket(state)
	to := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	q := spec.ReportAsk{Project: "acme", From: to.Add(-time.Hour), To: to}

	got, err := c.Report(t.Context(), q)
	if err != nil || len(got) != 1 || len(got[0].Sessions) != 1 {
		t.Fatalf("Report: %+v %v, want one agent with one session", got, err)
	}
	a, s := got[0], got[0].Sessions[0]
	if a.Agent != "hub" || a.Input != 1 || a.Output != 2 || a.CacheRead != 3 || a.CacheWrite != 4 || a.Unread != 5 || a.Notes != 6 {
		t.Errorf("the agent's counts: %+v", a)
	}
	if s.ID != "s1" || !s.Started.Equal(q.From) || !s.Woke || s.Transcript != "" || len(s.Sent) != 0 || !strings.Contains(s.SentUnread, "transcript reader") {
		t.Errorf("the session: %+v, want s1 from the span's start, woke, no path, its messages unread for want of a reader", s)
	}
	q.Project = "other"
	if _, err := c.Report(t.Context(), q); !errors.Is(err, spec.ErrEngineNotOwned) {
		t.Errorf("Report of a fleet not owned: %v, want ErrEngineNotOwned", err)
	}
}

// A fleet's span longer than one answer may hold comes back whole, every
// agent once and by name, a page at a time.
//
// What it costs when this fails: the morning report after a busy night
// fails with "unexpected EOF" and says nothing of the night.
func TestTheClientReadsASpanPastOneAnswer(t *testing.T) {
	t.Parallel()
	const agents = 60
	c := servedQueue(t, &rowsKeeper{rows: map[string]spec.AgentState{}, spanned: agents})
	to := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	got, err := c.Report(t.Context(), spec.ReportAsk{Project: "acme", From: to.Add(-12 * time.Hour), To: to})
	if err != nil {
		t.Fatalf("Report of %d agents: %v", agents, err)
	}
	if len(got) != agents {
		t.Fatalf("Report: %d agents, want %d", len(got), agents)
	}
	for i, a := range got {
		if want := fmt.Sprintf("builder-%03d", i); a.Agent != want || len(a.Sessions) != spanSessions || a.Sessions[0].SentUnread == "" {
			t.Fatalf("agent %d: %s with %d sessions, want %s with %d, each read or said unread", i, a.Agent, len(a.Sessions), want, spanSessions)
		}
	}
}
