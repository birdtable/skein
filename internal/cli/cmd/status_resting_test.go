package cmd

import (
	"slices"
	"strings"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet at rest lists the notes that wait for its agents under its line, with
// who each is for, who from and its age; what else an agent's note says stays
// out, and an inbox nobody can read is one line.
//
// What it costs when this fails: a note sent to a stopped agent is told as held
// and then seen nowhere, until somebody starts that agent.
func TestAFleetAtRestListsItsHeldNotes(t *testing.T) { //nolint:paralleltest // serial: captured output
	off := func(name, note string) AgentStatus {
		return AgentStatus{Name: name, State: string(contract.Exited), Note: note}
	}
	shown := func(agents ...AgentStatus) string {
		out, _ := capture(t, func() int {
			return sayStatus(envDirs(t), StatusReport{Project: "rules", Agents: agents}, StatusOptions{Fleet: true}, nil, true)
		})
		return out
	}
	out := shown(off("hub", "parked by hub; held: send-1 from operator, held 2h5m; held: send-2 from e2e, held 3m"), off("builder-1", "exited 0"),
		off("e2e", "held: send-3 from hub, held under a minute"))
	want := "3 agents. Start them: skein fleet start rules\n\n" +
		"  hub   held: send-1 from operator, held 2h5m\n  hub   held: send-2 from e2e, held 3m\n  e2e   held: send-3 from hub, held under a minute\n"
	if !strings.HasPrefix(out, want) || strings.Contains(out, "exited") || strings.Contains(out, "parked") {
		t.Errorf("it says:\n%s\nwant it to open:\n%s", out, want)
	}
	const unread = "held: held notes unread: no answer"
	if out := shown(off("a", unread), off("b", unread), off("c", unread), off("d", unread)); strings.Count(out, unread) != 1 || !strings.Contains(out, "4 agents   "+unread) {
		t.Errorf("an inbox that can't be read says:\n%s", out)
	}
}

// A fleet at rest says that the Engine's reading of it is old, or was read past,
// and nothing of a young one.
//
// What it costs when this fails: a person takes "nothing running" from a
// reading that no round has replaced (R5).
func TestAFleetAtRestSaysAnOldReading(t *testing.T) { //nolint:paralleltest // serial: captured output
	const line = "the Engine's reading, as said"
	for name, c := range map[string]struct {
		reading *statusread.ReadingAge
		said    bool
	}{
		"read live": {nil, true},
		"old":       {&statusread.ReadingAge{At: fleetNow().Add(-2 * spec.ReadingStaleAfter)}, true},
		"young":     {&statusread.ReadingAge{At: fleetNow()}, false},
	} {
		out, _ := capture(t, func() int {
			r := StatusReport{Project: "rules", Reading: c.reading, Agents: []AgentStatus{{Name: "hub", State: string(contract.Exited)}}}
			return sayStatus(envDirs(t), r, StatusOptions{Fleet: true}, []string{line}, true)
		})
		if !strings.Contains(out, "1 agent. Start them: ") || strings.HasPrefix(out, "  "+line+"\n") != c.said || strings.Contains(out, line) != c.said {
			t.Errorf("%s: it says:\n%s", name, out)
		}
	}
}

// The app reads the same notes for a fleet at rest, from the inbox itself.
//
// What it costs when this fails: the app shows a fleet at rest with nothing
// waiting, while skein fleet show lists a note.
func TestTheAppReadsTheNotesOfAFleetAtRest(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment, and it wires the inbox
	newProject(t, dispatchRoster)
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	d, now := envDirs(t), fleetNow()
	if err := inbox.Post(t.Context(), d, "acme", "builder", inbox.Note{ID: "send-1", At: now.Add(-3 * time.Minute), From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatal(err)
	}
	agents := []api.Agent{{Name: "hub", Kind: declaredKind}, {Name: "builder", Kind: declaredKind}}
	if got, want := restNotesOf(d, "acme", agents, now), []string{"builder   held: send-1 from hub, held 3m"}; !slices.Equal(got, want) {
		t.Errorf("it reads %q, want %q", got, want)
	}
}
