package loop

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	speccontract "github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/plan"
)

// racing is the machine's room, shared by two fleets, whose read of the
// starts' claims answers only once both fleets have read them, or a moment
// has passed: two fleets that both read before either claims both start, and
// the turn is what keeps the second read after the first claim.
type racing struct {
	*speccontract.Kept
	mu   sync.Mutex
	read int
	both chan struct{}
}

func (r *racing) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	rows, err := r.Kept.RoomHeld(ctx, machine)
	r.mu.Lock()
	if r.read++; r.read == 2 {
		close(r.both)
	}
	r.mu.Unlock()
	select {
	case <-r.both:
	case <-time.After(200 * time.Millisecond):
	}
	return rows, err
}

// slowLauncher is the machine's launcher, whose launch waits as racing's read
// does: the first start is still launching when the second fleet counts,
// so only its claim can stop the second.
type slowLauncher struct {
	*fakelauncher.Launcher
	room *racing
}

func (l slowLauncher) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	select {
	case <-l.room.both:
	case <-time.After(200 * time.Millisecond):
	}
	return l.Launcher.Start(ctx, project, agent, c)
}

// fleetOf is one fleet's Apply of a start of builder, through the turn on
// l's machine: its ledger lines, and the queue rows it held.
type fleetOf struct {
	mu     sync.Mutex
	lines  []spec.LedgerLine
	queued []string
}

func (f *fleetOf) deps(project string, l spec.Launcher, turn RoomTurn) plan.Deps {
	turn.Project, turn.Launcher = project, l
	return plan.Deps{Launcher: l, Runtime: &claude.Claude{Alive: proc.Alive}, Room: turn.Take,
		Spec: func(_ context.Context, a plan.Agent) (spec.StartSpec, error) {
			return spec.StartSpec{Project: project, Agent: a.Name, Kind: a.Kind, Dir: "/w/" + project + "/" + a.Name}, nil
		},
		Log: func(_ context.Context, l spec.LedgerLine) error {
			f.mu.Lock()
			f.lines = append(f.lines, l)
			f.mu.Unlock()
			return nil
		},
		Queue: func(_ context.Context, agent, _ string, _ bool) {
			f.mu.Lock()
			f.queued = append(f.queued, agent)
			f.mu.Unlock()
		},
		NewID: func() (string, error) { return "0f1e2d3c-4b5a-4968-8776-655443322110", nil },
		Now:   func() time.Time { return time.Unix(1792500000, 0) }, LastQueued: map[string]string{}}
}

// Two fleets on one machine, each with a start its own round admitted into
// one free place, or one start's worth of memory, launch side by side:
// exactly one starts. The other is queued on the guard that no longer fits,
// read again under the machine's turn as it launched, never failed, and its
// queued line is one the fleet's watch runs its next round for.
//
// What it costs when this fails: one freed place starts two waiters, and the
// machine runs past its cap, or past its memory floor (an end wakes every
// waiting fleet in the same second); or the loser is failed and not queued,
// and waits for its fleet's safety round.
func TestTwoFleetsWaitingOnOneFreedPlaceStartExactlyOne(t *testing.T) {
	t.Parallel()
	two, gig := 2, int64(1<<30)
	for name, c := range map[string]struct {
		guard  string
		guards *contract.Registry
	}{
		"the machine cap": {spec.GuardMachine, new(contract.Registry).MustAdd(guard.NameMachine, guard.Machine{Cap: &two})},
		"memory": {spec.GuardMemory, new(contract.Registry).MustAdd(guard.NameMemory, guard.Memory{
			Limits: &spec.MemoryLimits{Available: spec.Size{Text: "1G", Bytes: gig, OK: true}, PerStart: spec.Size{Text: "1G", Bytes: gig, OK: true}},
			Read:   func() spec.MemoryReading { free := 2*gig + gig/2; return spec.MemoryReading{Available: &free} }})},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			room := &racing{Kept: &speccontract.Kept{}, both: make(chan struct{})}
			l := slowLauncher{Launcher: fakelauncher.New(), room: room}
			l.Hold("acme", "hub") // the one place of two the machine cap leaves
			turn := RoomTurn{Locker: &machine.Fake{}, Path: "/state/_machine/room.lock", Wait: 5 * time.Second, Guards: c.guards,
				Room: room, Machine: "box", Now: time.Now}
			fleets := map[string]*fleetOf{"acme": {}, "tidy": {}}
			results := map[string][]plan.Result{}
			var mu sync.Mutex
			var wg sync.WaitGroup
			for project, f := range fleets {
				wg.Go(func() {
					agents := []plan.Agent{{Name: "builder", Kind: "builder", Effective: roster.Effective{Agent: "builder", Kind: "builder"}}}
					p := plan.Plan{Project: project, Actions: []plan.Action{{Do: plan.Start, Agent: "builder", Reason: "declared, not running", Bytes: gig}}}
					res := plan.Apply(t.Context(), p, agents, map[string]plan.Observed{}, f.deps(project, l, turn))
					mu.Lock()
					results[project] = res
					mu.Unlock()
				})
			}
			wg.Wait()
			started, lost := []string{}, ""
			for project, res := range results {
				if len(res) == 1 && res[0].Did == spec.LedgerStarted && res[0].Err == "" {
					started = append(started, project)
				} else {
					lost = project
				}
			}
			if len(started) != 1 {
				t.Fatalf("%d fleets started into one free place: %v; results %+v", len(started), started, results)
			}
			f := fleets[lost]
			if len(f.lines) != 1 || f.lines[0].Action != spec.LedgerQueued || !strings.Contains(f.lines[0].Reason, "read again as it launched") {
				t.Fatalf("the fleet that lost wrote %+v, want one queued line read again as it launched", f.lines)
			}
			if !slices.Equal(f.queued, []string{"builder"}) {
				t.Errorf("the fleet that lost queued %v, want builder", f.queued)
			}
			if _, wakes := plan.Reads(spec.Moved{Project: lost, Table: spec.MovedLedger, Agent: "builder", What: f.lines[0].Action}); !wakes {
				t.Errorf("its %s line runs no round of its fleet's", f.lines[0].Action)
			}
			if c.guard == spec.GuardMemory && !strings.HasPrefix(f.lines[0].Reason, "memory:") {
				t.Errorf("queued for %q, want the memory guard's reason", f.lines[0].Reason)
			}
		})
	}
}

// A turn another start holds past the wait refuses the launch as unread:
// queued on the machine, never launched and never failed.
//
// What it costs when this fails: a start launches with the machine's room
// unread (R4), or a slow launch elsewhere fails every waiting start.
func TestATurnNotTakenInItsWaitQueuesTheStartAsUnread(t *testing.T) {
	t.Parallel()
	lock := &machine.Fake{}
	held, err := lock.Lock("/state/_machine/room.lock", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	l := fakelauncher.New()
	f := &fleetOf{}
	turn := RoomTurn{Locker: lock, Path: "/state/_machine/room.lock", Wait: 50 * time.Millisecond, Guards: new(contract.Registry),
		Room: &speccontract.Kept{}, Machine: "box", Now: time.Now}
	agents := []plan.Agent{{Name: "builder", Kind: "builder", Effective: roster.Effective{Agent: "builder", Kind: "builder"}}}
	p := plan.Plan{Project: "tidy", Actions: []plan.Action{{Do: plan.Start, Agent: "builder", Reason: "declared, not running"}}}
	res := plan.Apply(t.Context(), p, agents, map[string]plan.Observed{}, f.deps("tidy", l, turn))
	if len(res) != 1 || res[0].Did != "" || slices.Contains(l.Calls, "start builder") {
		t.Fatalf("launched with the turn untaken: %+v, calls %v", res, l.Calls)
	}
	if len(f.lines) != 1 || f.lines[0].Action != spec.LedgerQueued || !strings.HasPrefix(f.lines[0].Reason, "unread: the machine's turn was not taken") {
		t.Errorf("wrote %+v, want one queued line saying the turn was unread", f.lines)
	}
}

// slow is a launcher whose launch takes 30 s, as a worktree and a Superset
// workspace can. It reads whether the machine's turn is held as its launch
// begins and a second into it, and closes done as its launch returns.
type slow struct {
	*fakelauncher.Launcher
	lock *machine.Fake
	path string
	held []bool
	once sync.Once
	done chan struct{}
}

func (s *slow) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	defer s.once.Do(func() { close(s.done) })
	s.held = append(s.held, s.lock.Held(s.path))
	<-time.After(time.Second) // the bubble's clock: no real wait
	s.held = append(s.held, s.lock.Held(s.path))
	<-time.After(29 * time.Second)
	return s.Launcher.Start(ctx, project, agent, c)
}

// A launch that takes 30 s holds the machine's turn for its count and its
// claim alone, never for the launch: the turn is free as the launch begins
// and a second into it. A second fleet's start in those 30 s takes the
// turn, counts the first start's claim as a place taken, and is queued
// before the first launch returns.
//
// What it costs when this fails: every fleet's start waits behind another
// fleet's worktree and Superset workspace, up to tens of seconds each, and
// a launch slower than the turn's wait queues every other start as unread.
func TestALaunchOf30SecondsHoldsTheMachinesTurnNoMoreThanASecond(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		two, path, lock := 2, "/state/_machine/room.lock", &machine.Fake{}
		l := &slow{Launcher: fakelauncher.New(), lock: lock, path: path, done: make(chan struct{})}
		l.Hold("acme", "hub")
		turn := RoomTurn{Locker: lock, Path: path, Guards: new(contract.Registry).MustAdd(guard.NameMachine, guard.Machine{Cap: &two}),
			Room: &speccontract.Kept{}, Machine: "box", Now: time.Now}
		agents := []plan.Agent{{Name: "builder", Kind: "builder", Effective: roster.Effective{Agent: "builder", Kind: "builder"}}}
		start := func(project string, f *fleetOf) []plan.Result {
			p := plan.Plan{Project: project, Actions: []plan.Action{{Do: plan.Start, Agent: "builder", Reason: "declared, not running"}}}
			return plan.Apply(t.Context(), p, agents, map[string]plan.Observed{}, f.deps(project, l, turn))
		}
		var first []plan.Result
		var wg sync.WaitGroup
		wg.Go(func() { first = start("acme", &fleetOf{}) })
		<-time.After(2 * time.Second)
		tidy := &fleetOf{}
		second := start("tidy", tidy)
		select {
		case <-l.done:
			t.Errorf("the second fleet's start was answered only after the first's launch returned")
		default:
		}
		wg.Wait()
		if !slices.Equal(l.held, []bool{false, false}) {
			t.Errorf("the turn was held as the launch began and a second into it: %v, want free both times", l.held)
		}
		if len(first) != 1 || first[0].Did != spec.LedgerStarted {
			t.Fatalf("the first fleet's start: %+v, want started", first)
		}
		if len(second) != 1 || second[0].Did != "" || len(tidy.lines) != 1 || tidy.lines[0].Action != spec.LedgerQueued ||
			!strings.HasPrefix(tidy.lines[0].Reason, "machine cap 2 reached") {
			t.Errorf("the second fleet's start: %+v, lines %+v, want queued on the machine cap the first's claim filled", second, tidy.lines)
		}
	})
}

// BenchmarkALaunchUnderTheTurnOnAMachineOf160Agents is what the turn adds to
// one start of a fleet of 40 on a machine of four such fleets: the lock,
// the machine's sessions listed, its 320 room rows (memory and a login for
// each agent) read, the two guards, and the start's claim written.
func BenchmarkALaunchUnderTheTurnOnAMachineOf160Agents(b *testing.B) {
	l, room, at := fakelauncher.New(), &speccontract.Kept{}, time.Unix(1792500000, 0)
	for f, project := range []string{"acme", "tidy", "kite", "lark"} {
		for i := range 40 {
			agent := "agent-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
			l.Hold(project, agent)
			for _, r := range []string{spec.RoomMemory, spec.RoomLogin} {
				_ = room.HoldRoom(b.Context(), spec.RoomHolding{Machine: "box", Resource: r, Holder: spec.RoomHolder(project, agent),
					Project: project, Amount: 1 << 28, Since: at.Add(-time.Duration(f*40+i) * time.Second)})
			}
		}
	}
	places, gig := 200, int64(1<<30)
	guards := new(contract.Registry).MustAdd(guard.NameMachine, guard.Machine{Cap: &places}).
		MustAdd(guard.NameMemory, guard.Memory{Limits: &spec.MemoryLimits{Available: spec.Size{Text: "1G", Bytes: gig, OK: true}},
			Read: func() spec.MemoryReading { free := 64 * gig; return spec.MemoryReading{Available: &free} }})
	turn := RoomTurn{Locker: &machine.Fake{}, Path: "/state/_machine/room.lock", Launcher: l, Guards: guards, Room: room,
		Machine: "box", Project: "acme", Now: func() time.Time { return at }}
	a, act := plan.Agent{Name: "agent-new", Kind: "builder"}, plan.Action{Do: plan.Start, Agent: "agent-new", Bytes: gig}
	b.ReportAllocs()
	for b.Loop() {
		done, err := turn.Take(b.Context(), a, act)
		if err != nil {
			b.Fatal(err)
		}
		done(true)
	}
}

// BenchmarkTheWakeFilterForEachMoveOfAnotherFleet is what a fleet's wake adds
// to the watch for each move of another fleet on the Engine's stream: one
// look at its table and what, and no read.
func BenchmarkTheWakeFilterForEachMoveOfAnotherFleet(b *testing.B) {
	moves := []spec.Moved{{Project: "acme", Table: spec.MovedEvents, Agent: "hub", What: spec.SpoolToolAfter},
		{Project: "acme", Table: spec.MovedLedger, Agent: "hub", What: spec.LedgerClosed}}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		_, _ = plan.Frees(moves[i%2])
	}
}

// Only a start's own claim is memory and a place to come: a row a round
// wrote for an agent that runs, beside its login, is in the machine's free
// memory already.
//
// What it costs when this fails: the memory of every running session is
// counted twice for Settle, and a start is refused on a machine with room.
func TestOnlyAStartsClaimIsReserved(t *testing.T) {
	t.Parallel()
	room := &speccontract.Kept{}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	hold := func(resource, agent string, amount int64, since time.Time) {
		t.Helper()
		if err := room.HoldRoom(t.Context(), spec.RoomHolding{Machine: "box", Resource: resource,
			Holder: spec.RoomHolder("acme", agent), Project: "acme", Amount: amount, Since: since}); err != nil {
			t.Fatal(err)
		}
	}
	// running: the round wrote both rows at once
	hold(spec.RoomMemory, "running", 1, now.Add(-time.Second))
	hold(spec.RoomLogin, "running", 1, now.Add(-time.Second))
	// launching: a claim, no login yet
	hold(spec.RoomMemory, "launching", 10, now.Add(-time.Second))
	// coming up: a claim a round has since seen running
	hold(spec.RoomMemory, "coming", 100, now.Add(-time.Minute))
	hold(spec.RoomLogin, "coming", 1, now.Add(-time.Second))
	turn := RoomTurn{Room: room, Machine: "box", Project: "acme", Launcher: fakelauncher.New(), Now: func() time.Time { return now }}
	s, unread := turn.read(t.Context(), plan.Agent{Name: "next"})
	if unread != "" {
		t.Fatal(unread)
	}
	if s.Fleet.Reserved != 110 || s.Fleet.Machine != 2 {
		t.Errorf("reserved %d and %d places, want 110 and 2: the claims of launching and coming", s.Fleet.Reserved, s.Fleet.Machine)
	}
}

// A start's claim is new though rows of the agent's last session are still
// held: it is reserved from now.
//
// What it costs when this fails: a restart after a crash reserves nothing,
// and a second fleet takes its place while it comes up.
func TestAClaimOverAnEndedSessionsRowsIsReserved(t *testing.T) {
	t.Parallel()
	room := &speccontract.Kept{}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for _, resource := range []string{spec.RoomMemory, spec.RoomLogin} {
		if err := room.HoldRoom(t.Context(), spec.RoomHolding{Machine: "box", Resource: resource,
			Holder: spec.RoomHolder("acme", "back"), Project: "acme", Amount: 1, Since: now.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	turn := RoomTurn{Room: room, Machine: "box", Project: "acme", Launcher: fakelauncher.New(),
		Locker: &machine.Fake{}, Path: "/state/_machine/room.lock", Guards: new(contract.Registry), Now: func() time.Time { return now }}
	if _, err := turn.Take(t.Context(), plan.Agent{Name: "back"}, plan.Action{Bytes: 7}); err != nil {
		t.Fatal(err)
	}
	other := turn
	other.Project = "tidy"
	s, unread := other.read(t.Context(), plan.Agent{Name: "next"})
	if unread != "" || s.Fleet.Reserved != 7 {
		t.Errorf("reserved %d (%s), want the claim's 7", s.Fleet.Reserved, unread)
	}
}
