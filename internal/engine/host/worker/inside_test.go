package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// insides is the Workers whose worker is loop in this process, for fleets,
// each with its name in WHO and its crash log beside its roster.
func insides(s *said, loop func(context.Context, spec.Fleet) error, fleets ...spec.Fleet) spec.Workers {
	return spec.Workers{
		Inside: loop,
		Env:    func(f spec.Fleet) []string { return []string{"WHO=" + f.Name} },
		Log:    func(f spec.Fleet) (string, error) { return filepath.Join(filepath.Dir(f.File), "crash.log"), nil },
		Fleets: func() ([]spec.Fleet, error) { return fleets, nil },
		Every:  20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	}
}

// Two fleets' loops run in this process, each with its own environment and
// folder. One panics: its stack is in its crash log and it is run again,
// and the other runs on, started once.
//
// What it costs when this fails: one fleet's panic ends the Engine, or a
// loop reads another fleet's environment and starts its agents there.
func TestAPanicInOneFleetsLoopInsideEndsNoOther(t *testing.T) {
	t.Parallel()
	dir, s := isolate.TempDir(t), newSaid()
	a, b := fleetIn(t, dir, "a"), fleetIn(t, dir, "b")
	var runs atomic.Int32
	inBackground(t, insides(s, func(ctx context.Context, f spec.Fleet) error {
		e, err := environ.From(ctx)
		if err != nil || !e.Carried() || e.Get("WHO") != f.Name || e.Dir() != filepath.Dir(f.File) {
			t.Errorf("%s runs as %q in %q (%v), want its own environment and folder", f.Name, e.Get("WHO"), e.Dir(), err)
		}
		if f.Name == "a" && runs.Add(1) == 1 {
			panic("boom")
		}
		<-ctx.Done()
		return nil
	}, a, b))
	until(t, s, nil, "a's loop run again", func() bool { return s.count("a's worker starts") == 2 && s.has("b's worker starts") })
	if !s.has("a's worker ended: panicked: boom") {
		t.Errorf("how a's loop ended was not said:\n%s", s)
	}
	if s.count("b's worker starts") != 1 || s.has("b's worker ended") {
		t.Errorf("b's loop did not run on:\n%s", s)
	}
	if log, err := os.ReadFile(filepath.Join(dir, "a", "crash.log")); err != nil || !strings.Contains(string(log), "boom") || !strings.Contains(string(log), "inside_test.go") {
		t.Errorf("a's crash log: %v, %q, want the panic with its stack", err, log)
	}
}

// A loop that does not return once it is told to end is left behind after
// its grace, and acts no more; the Engine's stop does not wait for it.
//
// What it costs when this fails: a hung loop keeps the Engine from ending,
// or starts an agent after its fleet was let go.
func TestALoopInsideThatDoesNotEndIsLeftAndActsNoMore(t *testing.T) {
	t.Parallel()
	s, hung, acted := newSaid(), make(chan struct{}), make(chan error, 1)
	w := insides(s, func(ctx context.Context, _ spec.Fleet) error {
		<-hung
		acted <- step.Act(ctx, func(context.Context) error { return nil })
		return nil
	}, fleetIn(t, isolate.TempDir(t), "a"))
	w.Grace = 20 * time.Millisecond
	stop := inBackground(t, w)
	until(t, s, nil, "a's loop", func() bool { return s.has("a's worker starts") })
	stop()
	close(hung)
	if err := <-acted; !errors.Is(err, step.ErrLeft) {
		t.Errorf("an act of a loop that was left: %v, want it refused", err)
	}
}
