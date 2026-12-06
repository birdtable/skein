package waits

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A wait is kept in the project's record until it is removed: asking for the
// same thing twice keeps one, the record comes back oldest first, an empty
// one is no waits, and one that does not decode is an error, never no waits.
// A wait that names no agent, repo, run or ref, or both a run and a ref, or
// no span of time, is refused.
//
// What it costs when this fails: an agent that asked to be told of a run is
// never told, or told twice, or a damaged record reads as nothing awaited.
func TestWaits(t *testing.T) {
	t.Parallel()
	ctx, d := context.Background(), paths.Dirs{State: t.TempDir()}
	at := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	run := Wait{Agent: "builder-2", Repo: "acme/shop", Run: "77", Since: at, Until: at.Add(4 * time.Hour), Created: at.Add(-time.Hour)}
	tag := Wait{Agent: "builder-2", Repo: "acme/shop", Ref: "v0.3.0", Since: at.Add(-time.Minute), Until: at.Add(time.Hour)}

	if got, err := List(d, "acme"); err != nil || got != nil {
		t.Fatalf("no record: %v %v", got, err)
	}
	for _, w := range []Wait{run, tag, run} {
		if err := Put(ctx, d, "acme", w); err != nil {
			t.Fatal(err)
		}
	}
	got, err := List(d, "acme")
	if err != nil || len(got) != 2 || !got[0].Same(tag) || got[1] != run {
		t.Fatalf("%+v %v", got, err)
	}
	if run.From() != run.Created || tag.From() != tag.Since {
		t.Errorf("a run wait reaches back to %v and a ref wait to %v", run.From(), tag.From())
	}
	if err := Remove(ctx, d, "acme", tag); err != nil {
		t.Fatal(err)
	}
	if got, err := List(d, "acme"); err != nil || len(got) != 1 || got[0] != run {
		t.Errorf("after a remove: %+v %v", got, err)
	}

	for name, w := range map[string]Wait{
		"no agent":      {Repo: "acme/shop", Run: "1", Since: at, Until: at.Add(time.Hour)},
		"no repo":       {Agent: "a", Run: "1", Since: at, Until: at.Add(time.Hour)},
		"no run or ref": {Agent: "a", Repo: "acme/shop", Since: at, Until: at.Add(time.Hour)},
		"a run and ref": {Agent: "a", Repo: "acme/shop", Run: "1", Ref: "main", Since: at, Until: at.Add(time.Hour)},
		"no span":       {Agent: "a", Repo: "acme/shop", Run: "1", Since: at, Until: at},
	} {
		if err := Put(ctx, d, "acme", w); err == nil {
			t.Errorf("a wait with %s was kept", name)
		}
	}

	path, err := Path(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"torn`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := List(d, "acme"); err == nil || got != nil {
		t.Errorf("a record that does not decode read as %+v %v", got, err)
	}
	if err := Put(ctx, d, "acme", run); err == nil {
		t.Error("a wait was written over a record that does not decode")
	}
	if _, err := List(paths.Dirs{}, "acme"); err == nil {
		t.Error("a record was read under no state folder")
	}
}
