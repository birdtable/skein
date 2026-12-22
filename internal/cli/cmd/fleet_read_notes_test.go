package cmd

import (
	"testing"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
)

// heldAsks counts, by agent, the asks for its held notes that reach the inbox.
type heldAsks struct {
	loop.Mail
	n map[string]int
}

func (m *heldAsks) Held(project, agent string) (loop.Held, error) {
	m.n[agent]++
	return m.Mail.Held(project, agent)
}

const notesRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 20

[agents]
hub = { kind = "lead", repo = "me/acme" }
builder-1 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
builder-2 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
`

// readAsks is how often a read of the notesRoster fleet asked each agent's
// held notes, the read a worker's round when round, a command's otherwise,
// over reads reads of one crew, a stop's waiting on a stand-down when once.
func readAsks(t *testing.T, round, once bool, reads int) map[string]int {
	t.Helper()
	p := newProject(t, notesRoster)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	if round {
		fl.AsRound()
		fl.Dry = func() bool { return false } // a worker's round applies; a dry run kicks nothing
	}
	if once {
		fl.Settled(t.Context(), "hub", loop.Request{}) // a stop's wait asks it before each read again
	}
	asks := &heldAsks{Mail: fl.Mail, n: map[string]int{}}
	fl.Mail = asks
	for range reads {
		fl.read(t.Context())
	}
	return asks.n
}

// A read of the fleet asks each agent's held notes once at most: the
// worker's round once each, for its count and its kick together, and a
// command's read only the on-demand agents', whose count wakes them, and no
// kick's, which is the worker's.
//
// What it costs when this fails: every round of every worker, and every
// park, asked each seat's held notes two or three times, about 1,400 calls a
// minute on a quiet fleet of forty.
func TestAFleetReadAsksEachAgentsHeldNotesOnce(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	for name, want := range map[string]map[string]int{
		"round":   {"hub": 1, "builder-1": 1, "builder-2": 1},
		"command": {"hub": 0, "builder-1": 1, "builder-2": 1},
	} {
		got := readAsks(t, name == "round", false, 1)
		for agent, n := range want {
			if got[agent] != n {
				t.Errorf("a %s's read asked %s's held notes %d times, want %d (all: %v)", name, agent, got[agent], n, got)
			}
		}
	}
}

// A stop's waits read the fleet every stopPoll, asking Settled between
// reads, and each agent's held notes are asked once over them all, while a
// worker's rounds read them afresh each round.
//
// What it costs when this fails: a stop waiting on a stand-down asked every
// on-demand seat's held notes four times a second, about 1,400 calls a
// minute while a stop --all waited.
func TestAStopsWaitsAskTheHeldNotesOnce(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	got := readAsks(t, false, true, 5)
	for _, agent := range []string{"builder-1", "builder-2"} {
		if got[agent] != 1 {
			t.Errorf("five reads of a stop's crew asked %s's held notes %d times, want 1 (all: %v)", agent, got[agent], got)
		}
	}
	if got := readAsks(t, true, false, 3); got["builder-1"] != 3 {
		t.Errorf("three rounds asked builder-1's held notes %d times, want 3, once a round: %v", got["builder-1"], got)
	}
}
