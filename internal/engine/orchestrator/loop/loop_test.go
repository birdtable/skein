package loop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// lines is a Say that keeps what it was told.
type lines []string

func (l *lines) say(format string, a ...any) { *l = append(*l, fmt.Sprintf(format, a...)) }

// The round lock is one per project: a second taker within a wait is
// refused and names the holder, a taker after the holder lets go gets it,
// and another project's lock is its own.
//
// What it costs when this fails: a watch's round and a person's apply plan
// the same start from one world, and both run it.
func TestTheRoundLockIsOnePerProject(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var warned lines
	held := Lock(t.Context(), d, "acme", warned.say, warned.say)
	if held == nil {
		t.Fatalf("no lock on a free project: %v", warned)
	}
	if l, by, ok := Within(t.Context(), d, "acme", 50*time.Millisecond, warned.say); ok || l != nil || by.PID == 0 {
		t.Errorf("a second taker got the held lock: %v, holder %+v", ok, by)
	}
	other, _, ok := Within(t.Context(), d, "shop", 0, warned.say)
	if !ok || other == nil {
		t.Errorf("shop's lock was refused while acme's was held")
	}
	_ = other.Release()
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	again, _, ok := Within(t.Context(), d, "acme", 0, warned.say)
	if !ok || again == nil {
		t.Errorf("the lock was refused once its holder let go")
	}
	_ = again.Release()
	if len(warned) != 0 {
		t.Errorf("a lock that was taken said %v", warned)
	}
}

// A lock that can't be taken at all, here with no state folder known, is
// said once through warn, and the round goes on without it.
//
// What it costs when this fails: a round with no lock either stops a
// person's apply for good or runs on with nothing said.
func TestARoundLockThatCantBeTakenIsSaidAndGoesOn(t *testing.T) {
	t.Parallel()
	var said, warned lines
	if l := Lock(t.Context(), paths.Dirs{}, "acme", said.say, warned.say); l != nil {
		t.Errorf("a lock with no state folder: %v", l)
	}
	if l, _, ok := Within(t.Context(), paths.Dirs{}, "acme", 0, warned.say); l != nil || !ok {
		t.Errorf("Within with no state folder: %v, %v; want nil and go on", l, ok)
	}
	if len(warned) != 2 || !strings.Contains(warned[0], "could not take acme's round lock") || len(said) != 0 {
		t.Errorf("said %v, warned %v", said, warned)
	}
}

// End lets the lock go before it delivers, so a send that waits on the
// lock is not held for the delivery.
//
// What it costs when this fails: a send queued under a round waits out the
// nudges of every idle agent.
func TestARoundsEndLetsTheLockGoFirst(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var said lines
	round := Lock(t.Context(), d, "acme", said.say, said.say)
	End(round, d, "acme", Running([]plan.Agent{{Name: "builder-2"}}, map[string]plan.Observed{}), map[string]int{}, func(string) string { return "" }, said.say)
	l, _, ok := Within(t.Context(), d, "acme", 0, said.say)
	if !ok || l == nil {
		t.Errorf("the lock was still held after the round ended")
	}
	_ = l.Release()
	if len(said) != 0 {
		t.Errorf("a round with no agent running said %v", said)
	}
}

// Running is the agents held and alive, each with its state: a dead one, or
// one no launcher holds, is not nudged.
//
// What it costs when this fails: a round's end writes to the hook of a
// session that is gone, or skips one that runs idle with notes waiting.
func TestRunningIsTheHeldAndAlive(t *testing.T) {
	t.Parallel()
	agents := []plan.Agent{{Name: "hub"}, {Name: "builder-2"}, {Name: "builder-3"}, {Name: "builder-4"}}
	observed := map[string]plan.Observed{
		"hub":       {Held: true, State: "idle"},
		"builder-2": {Held: true, Dead: true, State: "idle"},
		"builder-3": {State: "idle"},
	}
	if got := Running(agents, observed); len(got) != 1 || got["hub"] != "idle" {
		t.Errorf("running %v, want hub idle alone", got)
	}
}
