package acceptance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// waitKeeper is an Engine's keeper whose every fleet's waits are kept in
// rows. The machine's projects it keeps none of, and says so, so a command
// that asks for them is refused and the door's served call does not panic on
// the Keeper left nil.
type waitKeeper struct {
	door.Keeper
	rows waitRows
}

func (k waitKeeper) Rows(_ context.Context, fleet string) (door.Rows, error) { return k.rows, nil }

// ProjectRows is door.Keeper's: this keeper has no machine database.
func (waitKeeper) ProjectRows() (spec.ProjectRows, error) {
	return nil, errors.New("this keeper has no machine database")
}

// waitRows are a fleet's rows that keep its waits in kept.
type waitRows struct {
	door.Rows
	kept *contract.Kept
}

// PutWait is spec.WaitRecord's.
func (r waitRows) PutWait(ctx context.Context, project string, w spec.Wait) error {
	return r.kept.PutWait(ctx, project, w)
}

// serveWaits moves env's state to a folder short enough for a socket and
// serves an Engine's door there, which keeps waits; it returns what it
// keeps them in, read once the command that wrote has ended.
func serveWaits(t *testing.T, env map[string]string) *contract.Kept {
	t.Helper()
	env["XDG_STATE_HOME"] = testkit.ShortDir(t)
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	kept := &contract.Kept{}
	d, err := door.Open(t.Context(), door.Dir(state), waitKeeper{rows: waitRows{kept: kept}})
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it, which the client reads
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return kept
}

// A wait on a tag is only said by a dry run and recorded by --apply, in the
// Engine, for an agent of the roster and for the time --for gives; with no
// Engine it ends not ready, naming the line to type; a person, who has no
// inbox to tell, is refused.
//
// What it costs when this fails: an agent is told of a run it never asked
// for, or a wait is recorded by a dry run, or one a person made waits for
// a note nobody reads.
func TestAWaitIsRecordedOnlyOnApply(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	if r := run("wait", "acme/shop", "v0.3.0"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Stderr, "only an agent") {
		t.Errorf("a person's wait: exit %d:\n%s", r.Code, r.Out())
	}
	env["SKEIN_AGENT"] = "builder"
	before := tree(t, stateOf(env))
	r := run("wait", "acme/shop", "v0.3.0", "--for", "2h")
	if r.Code != 0 || !strings.Contains(r.Out(), "would tell builder once when the first run on v0.3.0") {
		t.Fatalf("a dry wait: exit %d:\n%s", r.Code, r.Out())
	}
	for p, sum := range tree(t, stateOf(env)) {
		if before[p] != sum {
			t.Errorf("a dry wait wrote %s", p)
		}
	}
	r = run("wait", "acme/shop", "v0.3.0", "--for", "2h", "--apply")
	if r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "skein up --apply --watch") {
		t.Errorf("a wait with no Engine: exit %d:\n%s", r.Code, r.Out())
	}
	kept := serveWaits(t, env)
	r = run("wait", "acme/shop", "v0.3.0", "--for", "2h", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "will tell builder once when the first run on v0.3.0") {
		t.Errorf("an applied wait: exit %d:\n%s", r.Code, r.Out())
	}
	got, err := kept.Waits(t.Context(), "tidy")
	if err != nil || len(got) != 1 || got[0].Agent != "builder" || got[0].Ref != "v0.3.0" || time.Until(got[0].Until) > 2*time.Hour || time.Until(got[0].Until) < time.Hour {
		t.Errorf("the Engine keeps %+v (%v), want builder's wait on v0.3.0 for 2h", got, err)
	}
	if r := run("wait", "acme", "v0.3.0", "--apply"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("a repo with no owner: exit %d:\n%s", r.Code, r.Out())
	}
}
