package engineclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// dirReader is a transcript reader whose ContextOf answers each agent its
// folder's length, read as the engine's.
type dirReader struct{ spec.TranscriptReader }

func (dirReader) ContextOf(_ []string, q spec.ContextAsk, _ time.Time) spec.ContextReading {
	out := spec.ContextReading{Agent: q.Agent, Context: new(len(q.Dir))}
	if q.Mode {
		out.Mode = "acceptEdits"
	}
	if q.LastText {
		out.LastText, out.LastUnread = "", "no transcript bound"
	}
	return out
}

// The client's ask for the agents' contexts reaches the engine whole, and
// each agent's reading comes back in the order asked, with the mode and the
// last text it asked for and why one is unread.
//
// What it costs when this fails: status asks for other agents than its own,
// or shows one agent's context beside another's name.
func TestTheClientReadsTheAgentsContexts(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader
	t.Cleanup(spec.RegisterTranscripts(dirReader{}))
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
	q := spec.ContextsAsk{Project: "acme", At: time.Date(2026, 12, 9, 0, 40, 0, 0, time.UTC), Homes: []string{"/home/a/.claude"},
		Agents: []spec.ContextAsk{{Agent: "hub", Dir: "/acme/hub", Mode: true}, {Agent: "builder-2", Dir: "/acme/builder-2", LastText: true}}}
	got, err := AtSocket(state).Contexts(t.Context(), q)
	if err != nil || len(got) != 2 || got[0].Agent != "hub" || *got[0].Context != len("/acme/hub") || got[1].Agent != "builder-2" || *got[1].Context != len("/acme/builder-2") ||
		got[0].Mode != "acceptEdits" || got[1].Mode != "" || got[1].LastUnread != "no transcript bound" {
		t.Errorf("Contexts: %+v %v", got, err)
	}
}
