package lifecycle

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A rename moves the configs the agent's starts kept to its new name, the
// config it started with last and its version, and leaves the old name none.
//
// What it costs when this fails: a renamed agent reads as never started, so
// the plan shows no key that changed since its start, and its old name
// still holds what it ran under.
func TestARenameMovesTheConfigsItsStartsKept(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	e := started("builder-2")
	e.Schema = roster.EffectiveSchema // as a resolved config holds it, which Started reads back
	if err := NewRecorder(wired{probed{version: "2.1.330"}}).Record(t.Context(), d, e); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := RenameAgent(t.Context(), d, "acme", "builder-2", "builder-3"); err != nil {
		t.Fatalf("RenameAgent: %v", err)
	}
	if got, err := startconfig.Started(t.Context(), d, "acme", "builder-3"); err != nil || got.Hash != e.Hash {
		t.Errorf("builder-3 started with %q (%v), want %q", got.Hash, err, e.Hash)
	}
	if _, err := startconfig.Started(t.Context(), d, "acme", "builder-2"); !errors.Is(err, startconfig.ErrNotStarted) {
		t.Errorf("builder-2 after the rename: %v, want none", err)
	}
	vs := versions(t, d)
	if len(vs) != 1 {
		t.Fatalf("%d versions kept, want 1", len(vs))
	}
	if _, err := configrecord.Version(t.Context(), d, "acme", "builder-3", vs[0].ID); err != nil {
		t.Errorf("builder-3's version %s: %v", vs[0].ID, err)
	}
}

// A rename keeps the name the agent had in the folder that moves, for its brief.
//
// What it costs when this fails: a renamed agent's brief says it left off nowhere, while
// its last NOW line stands under the old name.
func TestARenameKeepsTheNameTheAgentHad(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	from, err := d.Agent("acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(from, 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Second)
	if err := RenameAgent(t.Context(), d, "acme", "builder-2", "builder-3"); err != nil {
		t.Fatalf("RenameAgent: %v", err)
	}
	to, err := d.Agent("acme", "builder-3")
	if err != nil {
		t.Fatal(err)
	}
	if names, err := agentdir.FormerNames(to); err != nil || len(names) != 1 || names[0].Name != "builder-2" || names[0].Until.Before(start) {
		t.Errorf("builder-3 had the names %v (%v), want builder-2 until now", names, err)
	}
}
