package worker

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet whose worker is held, listed again as it was, stays held; the next
// Engine's pool runs its worker, whatever the last one held.
//
// What it costs when this fails: skein engine restart, the one command the
// app offers for a fleet skein stopped starting, starts nothing, and its
// queued agents wait for good.
func TestAHeldFleetRunsAgainUnderTheNextEngine(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	runs := filepath.Join(dir, "runs")
	acme := fleetIn(t, dir, "acme")
	acme.Kept = true
	read := make(chan struct{}, 1)
	program := fake.Program(t, dir, "dies", fake.AppendArgs(runs), fake.Exit(1))
	engine := func(s *said) spec.Workers {
		return spec.Workers{
			Program: program,
			Args:    func(f spec.Fleet) []string { return []string{f.Name} },
			Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
			Fleets: func() ([]spec.Fleet, error) {
				select {
				case read <- struct{}{}:
				default:
				}
				return []spec.Fleet{acme}, nil
			},
			Every: 20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
			Most: 2, Window: time.Hour,
		}
	}
	s := newSaid()
	stop := inBackground(t, engine(s))
	until(t, s, read, "acme's worker held", func() bool { return s.count("held since") == 1 })
	for range 5 {
		<-read // listed again, as it was
	}
	if got := ran(runs, "acme"); got != 2 {
		t.Fatalf("listed again, acme's held worker ran %d times, want its 2 before it was held:\n%s", got, s)
	}
	stop()
	next := newSaid()
	inBackground(t, engine(next))
	until(t, next, read, "acme's worker run by the next Engine", func() bool { return ran(runs, "acme") > 2 })
}
