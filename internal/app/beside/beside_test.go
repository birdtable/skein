package beside

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// dirs is a cache folder of the test's own.
func dirs(t *testing.T) paths.Dirs {
	t.Helper()
	return paths.Dirs{Cache: isolate.TempDir(t), State: isolate.TempDir(t)}
}

// A piece runs beside its caller: Start answers at once while the work
// still runs, the kept record says it runs and since when, a second start
// of the same name is refused while it does, and once it ends the record
// says what it came to.
//
// What it costs when this fails: the round waits on the walk it handed off,
// and a cold prune passes round_limit and the watchdog ends the worker.
func TestAPieceRunsBesideItsCaller(t *testing.T) {
	t.Parallel()
	d := dirs(t)
	release, began := make(chan struct{}), make(chan struct{})
	var said []string
	r := New(t.Context(), d, "acme", time.Now, func(f string, a ...any) { said = append(said, f) })
	slow := func(context.Context) (string, error) {
		close(began)
		<-release
		return "40 folders walked", nil
	}
	// the work blocks until release, closed only below: Start answering at
	// all is Start not waiting on it
	if !r.Start(context.Background(), "prune", time.Minute, slow) {
		t.Fatal("the first start of prune was refused")
	}
	<-began
	if r.Start(context.Background(), "prune", time.Minute, slow) {
		t.Fatal("a second prune started while the first ran")
	}
	ps, err := Kept(d, "acme")
	if err != nil || len(ps) != 1 || !ps[0].Running() || ps[0].Name != "prune" {
		t.Fatalf("kept while it runs: %+v, %v; want prune running", ps, err)
	}
	if got := Said(ps[0]); !strings.HasPrefix(got, "prune running since ") {
		t.Errorf("Said while it runs: %q", got)
	}
	close(release)
	r.Wait()
	ps, err = Kept(d, "acme")
	if err != nil || len(ps) != 1 || ps[0].Running() || ps[0].Result != "40 folders walked" || ps[0].Cut {
		t.Fatalf("kept once it ended: %+v, %v", ps, err)
	}
	if len(said) != 1 {
		t.Errorf("lines said: %q, want the piece's end once", said)
	}
}

// A piece's bound ends its context, not the process: the work stops, keeps
// what it has, and the record says it was cut at its bound.
//
// What it costs when this fails: background work runs without end, or ends
// the worker as the round's watchdog does.
func TestAPieceStopsAtItsBound(t *testing.T) {
	t.Parallel()
	d := dirs(t)
	r := New(t.Context(), d, "acme", time.Now, nil)
	r.Start(context.Background(), "prune", 20*time.Millisecond, func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "12 folders walked", ctx.Err()
	})
	r.Wait()
	ps, err := Kept(d, "acme")
	if err != nil || len(ps) != 1 || !ps[0].Cut || ps[0].Result != "12 folders walked" {
		t.Fatalf("kept: %+v, %v; want prune cut at its bound with what it walked", ps, err)
	}
	if got := Said(ps[0]); !strings.Contains(got, "stopped at its bound") {
		t.Errorf("Said: %q", got)
	}
}

// A piece the worker before left running is kept as ended with that worker
// by the next worker's runner: no process runs it, and status never says it
// runs.
//
// What it costs when this fails: status says a prune runs for good after a
// worker that ran one was ended.
func TestAPieceLeftRunningEndsWithItsWorker(t *testing.T) {
	t.Parallel()
	d := dirs(t)
	first := New(t.Context(), d, "acme", time.Now, nil)
	stop := make(chan struct{})
	first.Start(context.Background(), "prune", time.Minute, func(context.Context) (string, error) { <-stop; return "", nil })
	New(t.Context(), d, "acme", time.Now, nil)
	ps, err := Kept(d, "acme")
	if err != nil || len(ps) != 1 || ps[0].Running() || ps[0].Failed == "" {
		t.Fatalf("kept after a new worker: %+v, %v; want prune ended with its worker", ps, err)
	}
	close(stop)
	first.Wait()
}
