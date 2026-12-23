package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// listedList lists its fleets, and counts what is handed to it.
type listedList struct {
	spec.FleetList
	fleets []spec.Fleet
	hands  int
}

func (l *listedList) Read(context.Context) ([]spec.Fleet, error) { return l.fleets, nil }

func (l *listedList) Hand(context.Context, spec.Fleet) (bool, error) { l.hands++; return false, nil }

// up --apply --watch of a fleet already listed hands it over again only
// where the Engine holds its worker, and says so; a dry run says it alone.
// An agent's is refused, naming the line a person runs. A fleet that is not
// held, or where another one is, is left as it is and nothing is said, and
// one whose keeping can't be read is said unread. One held until an act of its
// last loop has ended starts again by itself, so it is said and left.
//
// What it costs when this fails: a person starts a held fleet, reads that
// its watch runs, and nothing does; or an agent restarts a crash loop.
func TestUpWatchHandsAHeldFleetOverAgain(t *testing.T) {
	held := func(fleet string) []spec.Keeping {
		return []spec.Keeping{{Fleet: fleet, State: spec.KeepingHeld, Since: time.Date(2026, 12, 22, 13, 2, 0, 0, time.UTC), Ends: 5}}
	}
	acting := held("acme")
	acting[0].Acting = true
	for _, c := range []struct {
		name, agent string
		dry         bool
		looks       engineLooks
		code, hands int
		say         string // "" for nothing said
	}{
		{name: "held", looks: engineLooks{ks: held("acme")}, hands: 1, say: "acme's worker again  held since 2026-12-22T13:02:00Z, after it ended 5 times; its ends are counted anew"},
		{name: "held, dry", dry: true, looks: engineLooks{ks: held("acme")}, say: "would start      acme's worker again"},
		{name: "held, an agent's", agent: "hub", looks: engineLooks{ks: held("acme")}, code: ending.Code(ending.Refused), say: "only a person starts it again: skein fleet start --apply --watch"},
		{name: "held by an act under way", looks: engineLooks{ks: acting}, say: "acme's worker is held since 2026-12-22T13:02:00Z, until something its last loop began has ended, and starts again by itself then"},
		{name: "kept", looks: engineLooks{ks: []spec.Keeping{{Fleet: "acme", State: spec.KeepingKept}}}},
		{name: "another held", looks: engineLooks{ks: held("tidy")}},
		{name: "Engine down", looks: engineLooks{kerr: spec.ErrEngineDown}},
		{name: "unread", looks: engineLooks{kerr: errors.New("no answer in 1 s")}, say: "whether acme's worker is held could not be read: no answer in 1 s"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("SKEIN_AGENT", c.agent)
			swap(t, &EngineLooks, func(string) spec.EngineLook { return c.looks })
			dryRun(t, c.dry)
			f := spec.Fleet{Name: "acme", File: "/acme/skein.toml"}
			list := &listedList{fleets: []spec.Fleet{f}}
			out, code := capture(t, func() int { return handOver(t.Context(), "state", list, f, func() error { return nil }) })
			if code != c.code || list.hands != c.hands || !strings.Contains(out, c.say) || c.say == "" && strings.TrimSpace(out) != "" {
				t.Errorf("exit %d, %d hands; want %d, %d, saying %q:\n%s", code, list.hands, c.code, c.hands, c.say, out)
			}
		})
	}
}

// Status says a fleet's worker is held, since when and what starts it, also
// where the Engine still lists the fleet's loop, whose last rounds it keeps;
// nothing of it where the worker is kept or another fleet's is held; and
// unread where it could not be read.
//
// What it costs when this fails: status shows the agents of a fleet that no
// round looks after, and nobody knows.
func TestStatusSaysTheFleetsWorkerIsHeld(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLooks
	ks := []spec.Keeping{{Fleet: "acme", State: spec.KeepingHeld, Since: time.Date(2026, 12, 22, 13, 2, 0, 0, time.UTC), Ends: 5}}
	acting := []spec.Keeping{{Fleet: "acme", State: spec.KeepingHeld, Since: ks[0].Since, Ends: 1, Acting: true}}
	loop := spec.EngineOwnRun{Processes: []spec.EngineProcess{{Role: spec.ProcessLoop, PID: 1, Fleet: "acme"}}}
	for _, c := range []struct {
		name, fleet  string
		looks        engineLooks
		line, unread string
	}{
		{name: "held", fleet: "acme", looks: engineLooks{ks: ks}, line: "the fleet's worker is held since 2026-12-22T13:02:00Z, after it ended 5 times, so no round runs: skein fleet start --apply --watch starts it again; the Engine's log says why it ended"},
		{name: "another's", fleet: "tidy", looks: engineLooks{ks: ks}},
		{name: "held, its loop's rounds listed still", fleet: "acme", looks: engineLooks{ks: ks, run: loop}, line: "the fleet's worker is held since 2026-12-22T13:02:00Z, after it ended 5 times, so no round runs: skein fleet start --apply --watch starts it again; the Engine's log says why it ended"},
		{name: "held by an act under way", fleet: "acme", looks: engineLooks{ks: acting}, line: "the fleet's worker is held since 2026-12-22T13:02:00Z, until something its last loop began has ended, so no round runs: it starts again by itself then"},
		{name: "it runs", fleet: "acme", looks: engineLooks{ks: []spec.Keeping{{Fleet: "acme", State: spec.KeepingKept}}, run: loop}},
		{name: "unread", fleet: "acme", looks: engineLooks{kerr: errors.New("no answer in 1 s")}, unread: "whether the fleet's worker is held: no answer in 1 s"},
	} {
		swap(t, &EngineLooks, func(string) spec.EngineLook { return c.looks })
		var r StatusReport
		markWorkerCost(t.Context(), "state", c.fleet, &r)
		if got := strings.Join(r.HeldLine(upWatchLine()), "\n"); got != c.line {
			t.Errorf("%s: status says %q, want %q", c.name, got, c.line)
		}
		if got := strings.Join(r.Unread, "\n"); got != c.unread {
			t.Errorf("%s: unread %q, want %q", c.name, got, c.unread)
		}
	}
}
