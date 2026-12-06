package index

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// Each of a project's agents' last hook event at or before a past
// moment, across its sessions, and whether a later event of the after
// kinds in that session came by then. An event after the moment, before
// From, of another project or of a kind not asked for says nothing.
//
// What it costs when this fails: the view's past snapshot shows an agent
// as it was after the moment asked about, or another project's agent.
func TestLatestAtIsEachAgentsLastEventByThatMoment(t *testing.T) {
	t.Parallel()
	x := open(t, t.TempDir())
	ev := func(session, project, agent, kind, detail string, mins int, off int64) fact.Event {
		return fact.Event{Session: session, Project: project, Agent: agent, Kind: kind, Detail: detail, At: t0.Add(time.Duration(mins) * time.Minute), Offset: off}
	}
	events := fact.Facts{Events: []fact.Event{
		ev("h1", "acme", "hub", "session.start", "", 0, 0),
		ev("h1", "acme", "hub", "turn.start", "", 10, 10),
		ev("h1", "acme", "hub", "attention", "permission", 20, 20),
		ev("h1", "acme", "hub", "tool.after", "", 25, 30),
		ev("h1", "acme", "hub", "turn.end", "", 40, 40),
		ev("b1", "acme", "builder-2", "session.start", "", 5, 50),
		ev("b1", "acme", "builder-2", "session.end", "", 15, 60),
		ev("b2", "acme", "builder-2", "turn.start", "", 30, 70), // a second session of the same agent
		ev("o1", "other", "hub", "turn.start", "", 22, 80),
	}}
	p := filepath.Join(t.TempDir(), "2026-10-21.jsonl")
	id := file(t, p, []byte(strings.Repeat("x", 100)))
	id.Kind = Spool
	if _, err := x.Round(ctx, Budget{}, func(tx Tx) error { return tx.Advance(id, p, Position{}, id.Size, nil, events) }); err != nil {
		t.Fatal(err)
	}
	kinds := []string{"session.start", "session.end", "turn.start", "turn.end", "attention"}
	after := []string{"tool.after"}
	at := func(mins int) map[string]Latest {
		t.Helper()
		got, err := x.Read().LatestAt(ctx, LatestAtQuery{Project: "acme", Agents: []string{"hub", "builder-2", "nobody"}, Kinds: kinds, After: after,
			From: t0, At: t0.Add(time.Duration(mins) * time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := at(22); len(got) != 2 || got["hub"].Kind != "attention" || got["hub"].Detail != "permission" || got["hub"].After ||
		got["hub"].Session != "h1" || got["builder-2"].Kind != "session.end" || got["builder-2"].Session != "b1" {
		t.Errorf("at 22 minutes, before the wait was answered: %+v", got)
	}
	if got := at(26); !got["hub"].After {
		t.Errorf("at 26 minutes, after the tool ran: %+v", got["hub"])
	}
	if got := at(35); got["builder-2"].Kind != "turn.start" || got["builder-2"].Session != "b2" {
		t.Errorf("at 35 minutes, the agent's second session: %+v", got["builder-2"])
	}
	got, err := x.Read().LatestAt(ctx, LatestAtQuery{Project: "acme", Agents: []string{"hub"}, Kinds: kinds, From: t0.Add(12 * time.Minute), At: t0.Add(14 * time.Minute)})
	if err != nil || len(got) != 0 {
		t.Errorf("nothing between From and At: %+v, %v", got, err)
	}
}
