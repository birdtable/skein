package lifecycle

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// heldSource is a phase source whose read starts, says so, and answers only
// once the test lets it: a fetch the test can see begun and still running.
type heldSource struct {
	body    []byte
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
	fetched atomic.Int32
}

func (s *heldSource) Read(ctx context.Context, fetch bool) ([]byte, error) {
	if s.calls.Add(1) == 1 {
		close(s.started)
	}
	if fetch {
		s.fetched.Add(1)
	}
	select {
	case <-s.release:
		return s.body, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Plan's and up's first phase check takes the fresh read begun before the
// fleet's read (AheadPhase): the fetch starts before any check asks, runs
// while the crew reads, and the check asks the source nothing of its own.
// On the four-fleet machine the fetch was 0.9 s of up's plan, after a
// fleet read of 3.5 s it could have run beside.
//
// What it costs when this fails: every up and plan waits a network fetch
// after reading the fleet, or reads the phase twice.
func TestPlansFirstPhaseCheckTakesTheReadBegunBeforeIt(t *testing.T) {
	t.Parallel()
	roster := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n" +
		"[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n" +
		"[states.paused]\nroles = [\"lead\"]\n" +
		"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"
	f, err := rostertree.ParseRoster("skein.toml", []byte(roster))
	if err != nil {
		t.Fatal(err)
	}
	src := &heldSource{body: []byte(`{"phase":"paused","decision":"ruling 12"}`), started: make(chan struct{}), release: make(chan struct{})}
	source := func(paths.Dirs, *domainroster.Formation) (observe.PhaseSource, error) { return src, nil }
	dirs := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
	now := func() time.Time { return time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC) }

	ahead := AheadPhase(t.Context(), f, dirs, now, source)
	select {
	case <-src.started:
	case <-time.After(30 * time.Second):
		t.Fatal("the phase read had not begun before any check asked for it")
	}
	close(src.release) // the crew's read is done; the fetch answers

	releases, read := true, false
	g := PhaseGuard(f, dirs, now, PhaseFirst{Releases: &releases, Read: &read, Ahead: ahead}, source)
	v := g.Check(t.Context(), contract.Start{Kind: "builder"})
	if !v.Refused || !strings.Contains(v.Reason, "phase paused (ruling 12) allows no builder") {
		t.Errorf("the check did not take the read begun ahead: %+v", v)
	}
	if v := g.Check(t.Context(), contract.Start{Kind: "lead"}); v.Refused {
		t.Errorf("a lead is refused in a phase that allows it: %s", v.Reason)
	}
	if c, fe := src.calls.Load(), src.fetched.Load(); c != 1 || fe != 1 {
		t.Errorf("the source was asked %d times, fetched %d; want once, fetched", c, fe)
	}
	if !read {
		t.Error("the crew does not note its phase read, so a later check reads fresh again")
	}
	if AheadPhase(t.Context(), &domainroster.Formation{Project: "acme"}, dirs, now, source) != nil {
		t.Error("a roster with no [phase] begins a phase read")
	}
}
