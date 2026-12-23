package plan

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// started records e as the config name was started with, under d.
func started(t *testing.T, d paths.Dirs, name, model, hash string) roster.Effective {
	t.Helper()
	e := roster.Effective{Schema: roster.EffectiveSchema, Project: "acme", Agent: name, Model: model, Hash: hash}
	if err := startconfig.Record(t.Context(), d, e); err != nil {
		t.Fatal(err)
	}
	return e
}

// TestPlanShowsARunningAgentsChangedKey is the package gate of the changed-key line: a
// running agent whose model changed in the roster since its start is one
// line, its old and new value and that it applies at its next start, and
// the plan differs; an unchanged running agent, a stopped one whose model
// changed (its next start takes the roster's anyway) and one no start
// recorded a config for say nothing. A recorded config that cannot be
// read is a warning, never unchanged (R5).
//
// What it costs when this fails: a roster edit under a running fleet shows
// nothing in plan, and the steward reads each change back by hand.
func TestPlanShowsARunningAgentsChangedKey(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	moved := started(t, d, "builder-2", "vendor-a", "0123456789ab")
	same := started(t, d, "builder-3", "vendor-a", "0123456789ac")
	stopped := started(t, d, "builder-4", "vendor-a", "0123456789ad")
	moved.Model, stopped.Model = "vendor-b", "vendor-b"
	running := Observed{Held: true}
	w := World{Project: "acme",
		Agents: []Agent{
			{Name: "builder-2", Effective: moved},
			{Name: "builder-3", Effective: same},
			{Name: "builder-4", Effective: stopped},
			{Name: "builder-5", Effective: roster.Effective{Model: "vendor-b"}},
		},
		Observed: map[string]Observed{"builder-2": running, "builder-3": running, "builder-5": running}}
	changes, unread := ConfigChanges(t.Context(), w, d)
	if len(unread) != 0 {
		t.Fatalf("unread: %q", unread)
	}
	lines := make([]string, len(changes))
	for i, c := range changes {
		lines[i] = c.Line()
	}
	if want := "builder-2: model vendor-a -> vendor-b, applies at its next start"; strings.Join(lines, "\n") != want {
		t.Errorf("lines = %q, want only %q", lines, want)
	}
	if p := (Plan{Changes: changes}); !p.Drift() {
		t.Error("a plan with a changed key does not differ, so plan would end 0")
	}
	if p := (Plan{}); p.Drift() {
		t.Error("an empty plan differs")
	}

	// A config the start recorded that no longer reads is said, not taken as the roster's.
	w.Observed = map[string]Observed{"builder-2": running}
	if _, unread := ConfigChanges(t.Context(), w, paths.Dirs{}); len(unread) != 1 || !strings.Contains(unread[0], "builder-2: the config its start recorded is unread") {
		t.Errorf("an unread record: %q", unread)
	}
}
