package engine

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// sink keeps what a step allocated reachable, so the compiler keeps the
// allocation.
var sink []byte //nolint:gochecknoglobals // a test's allocation, kept from the compiler

// A round's cost is read from its start to its end: its wall time and CPU
// time, what the heap was given in it, each step's wall time, a step run
// twice counted once with both times, the ledger asks and lines it made, and
// what it asked of the databases, by message.
//
// What it costs when this fails: a worker's round says nothing of what it
// cost, and a round that grows with history is found only by sampling the
// process after an install.
func TestARoundsCPUAllocationsStepsAndCountsAreRead(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC)
	cpu, asks, lines := 2*time.Second, int64(7), int64(100)
	database := map[string]int64{"Queued": 4, "Holds": 2}
	r := &Rounds{
		Now:   func() time.Time { return at },
		CPU:   func() (time.Duration, error) { return cpu, nil },
		Asked: func() Asked { return Asked{Asks: asks, Lines: lines} },
		Database: func() map[string]int64 {
			return maps.Clone(database)
		},
	}
	rd := r.Start("the ledger moved")
	rd.Step("reading")
	at = at.Add(40 * time.Millisecond)
	sink = make([]byte, 4<<20)
	asks, lines = asks+3, lines+250
	database["Queued"], database["PutQueued"] = 6, 1
	rd.Step("apply")
	at = at.Add(30 * time.Millisecond)
	rd.Step("reading")
	at = at.Add(10 * time.Millisecond)
	cpu += 120 * time.Millisecond
	rd.End()

	got := r.Last()
	if len(got) != 1 {
		t.Fatalf("rounds kept: %+v", got)
	}
	g := got[0]
	if g.Why != "the ledger moved" || !g.At.Equal(at) || g.WallMS != 80 {
		t.Errorf("why %q, at %v, wall %v ms; want the trigger, %v and 80 ms", g.Why, g.At, g.WallMS, at)
	}
	if g.CPUMS == nil || *g.CPUMS != 120 || len(g.Unread) != 0 {
		t.Errorf("cpu %v ms, unread %v; want 120 ms read", g.CPUMS, g.Unread)
	}
	if g.AllocBytes < 4<<20 {
		t.Errorf("allocated %d bytes in the round, want at least the step's %d", g.AllocBytes, 4<<20)
	}
	if g.GCCPUMS < 0 {
		t.Errorf("the collector's CPU is %v ms", g.GCCPUMS)
	}
	want := []spec.EngineRoundStep{{Step: "reading", MS: 50}, {Step: "apply", MS: 30}}
	if len(g.Steps) != len(want) || g.Steps[0] != want[0] || g.Steps[1] != want[1] {
		t.Errorf("steps %+v, want %+v", g.Steps, want)
	}
	if g.LedgerAsks != 3 || g.LedgerLines != 250 {
		t.Errorf("ledger asks %d and lines %d, want 3 and 250: the round's, not the process's", g.LedgerAsks, g.LedgerLines)
	}
	if want := map[string]int64{"Queued": 2, "PutQueued": 1}; !maps.Equal(g.Database, want) {
		t.Errorf("asked of the databases %v, want %v: the round's, and no name it did not ask", g.Database, want)
	}
	r.Start("nothing moved").End()
	if g := r.Last()[1]; g.Database != nil {
		t.Errorf("a round that asked the databases nothing says %v, want none", g.Database)
	}
}

// A round whose CPU time is not read says so, and holds no 0 for it (R5):
// with no reader, and with a reader that fails.
//
// What it costs when this fails: a round that was not measured reads as
// one that cost nothing.
func TestARoundsCPUNotReadIsUnreadNotZero(t *testing.T) {
	t.Parallel()
	for name, cpu := range map[string]func() (time.Duration, error){
		"no reader":       nil,
		"a reader failed": func() (time.Duration, error) { return 0, errors.New("refused") },
	} {
		r := &Rounds{Now: time.Now, CPU: cpu}
		r.Start("why").End()
		g := r.Last()[0]
		if g.CPUMS != nil || len(g.Unread) != 1 || !strings.HasPrefix(g.Unread[0], "cpu: ") {
			t.Errorf("%s: cpu %v, unread %v; want none read and why", name, g.CPUMS, g.Unread)
		}
		if g.Steps == nil {
			t.Errorf("%s: a round of no step has null steps", name)
		}
	}
}

// A worker keeps its last RoundsKept rounds, oldest first, and a nil Rounds
// measures nothing.
//
// What it costs when this fails: the memory a worker tells grows with every
// round it ran, past what the door reads.
func TestAWorkerKeepsItsLastRounds(t *testing.T) {
	t.Parallel()
	r := &Rounds{Now: time.Now}
	for i := range RoundsKept + 5 {
		r.Start(strings.Repeat("x", i)).End()
	}
	got := r.Last()
	if len(got) != RoundsKept || len(got[0].Why) != 5 || len(got[RoundsKept-1].Why) != RoundsKept+4 {
		t.Errorf("kept %d rounds, the first's trigger %d long, want %d from the sixth", len(got), len(got[0].Why), RoundsKept)
	}
	long := &Rounds{Now: time.Now}
	long.Start(strings.Repeat("é", whyKept)).End()
	if w := long.Last()[0].Why; len(w) > whyKept || strings.ContainsRune(w, '�') {
		t.Errorf("a long trigger is kept as %d bytes, %q", len(w), w)
	}
	var none *Rounds
	rd := none.Start("why")
	rd.Step("reading")
	rd.End()
	if none.Last() != nil {
		t.Error("a nil Rounds kept a round")
	}
}

// A command the worker serves is measured as a round is and kept apart,
// named by its command, so the budget run reads what a served park asked
// of the ledger and a round's figures hold no command's.
//
// What it costs when this fails: a served command's cost is either
// unread or folded into the rounds, and a park that decodes the whole
// history passes the budget run.
func TestAServedCommandIsKeptApartFromTheRounds(t *testing.T) {
	t.Parallel()
	var asks Asked
	r := &Rounds{Now: time.Now, Asked: func() Asked { return asks }}
	r.Start("a round").End()
	rd := r.Serve("park")
	asks = Asked{Asks: 1, Lines: 3}
	rd.End()
	if rounds := r.Last(); len(rounds) != 1 || rounds[0].Why != "a round" {
		t.Errorf("the rounds kept %+v, want the round alone", rounds)
	}
	if s := r.Served(); len(s) != 1 || s[0].Why != "park" || s[0].LedgerAsks != 1 || s[0].LedgerLines != 3 {
		t.Errorf("the served kept %+v, want the park with 1 ask and 3 lines", s)
	}
	var none *Rounds
	none.Serve("park").End()
	if none.Served() != nil {
		t.Error("a nil Rounds kept a command served")
	}
}

// A round failed keeps its error, cut to whyKept bytes, and one that ran
// keeps none.
//
// What it costs when this fails: status can't tell a fleet whose every
// round fails from one whose rounds run.
func TestARoundKeepsWhyItFailed(t *testing.T) {
	t.Parallel()
	r := &Rounds{Now: time.Now}
	rd := r.Start("the floor timer")
	rd.Fail(errors.New(strings.Repeat("x", 2*whyKept)))
	rd.End()
	rd = r.Start("the floor timer")
	rd.Fail(nil)
	rd.End()
	got := r.Last()
	if len(got) != 2 || got[0].Failed != strings.Repeat("x", whyKept) || got[1].Failed != "" {
		t.Errorf("rounds: %+v", got)
	}
	var none *Round
	none.Fail(errors.New("nothing measured")) // a nil round measures nothing
}

// A round names the processes it started: each step its own count, a step
// run twice counted once with both, and the round each by what it ran.
//
// What it costs when this fails: a round says it started 20 processes and
// not which step started them or what they were, so the cost of an idle
// fleet is found only by reading the code (16 Dec).
func TestARoundNamesTheProcessesEachStepStarted(t *testing.T) { //nolint:paralleltest // serial: it counts the process's own starts, which a test beside it adds to
	at := time.Date(2026, 12, 16, 7, 0, 0, 0, time.UTC)
	r := &Rounds{Now: func() time.Time { return at }}
	rd := r.Start("a safety round")
	rd.Step("repairs")
	runcost.Started("git fetch")
	runcost.Started("git status")
	rd.Step("reading")
	runcost.Started("tmux list-sessions")
	rd.Step("repairs")
	runcost.Started("git status")
	rd.Step("report")
	rd.End()

	g := r.Last()[0]
	if g.Children != 4 {
		t.Errorf("the round started %d processes, want 4", g.Children)
	}
	want := map[string]int64{"git fetch": 1, "git status": 2, "tmux list-sessions": 1}
	if len(g.Starts) != len(want) {
		t.Errorf("starts %v, want %v", g.Starts, want)
	}
	for what, n := range want {
		if g.Starts[what] != n {
			t.Errorf("starts %v, want %v", g.Starts, want)
		}
	}
	steps := map[string]int64{}
	for _, s := range g.Steps {
		steps[s.Step] = s.Children
	}
	if steps["repairs"] != 3 || steps["reading"] != 1 || steps["report"] != 0 || len(steps) != 3 {
		t.Errorf("steps %+v, want repairs 3, reading 1, report 0", g.Steps)
	}
}

// A round whose loop was left behind is not kept when it ends late, since the
// fleet's next loop keeps its rounds in the same place; one in no step, or in
// a step that runs, is.
//
// What it costs when this fails: a hung round that wakes is taken for the
// fleet's last, and the Engine stops, or stays up, by what it read long ago.
func TestARoundLeftBehindIsNotKept(t *testing.T) {
	t.Parallel()
	r := &Rounds{Now: time.Now}
	r.Start("in time").EndIn(t.Context())
	r.Start("left").EndIn(leftstep.Context(t))
	if got := r.Last(); len(got) != 1 || got[0].Why != "in time" {
		t.Errorf("the rounds kept: %+v, want the one in time alone", got)
	}
}
