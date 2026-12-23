package loop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// startsAny is a runtime whose start and resume are a command line and
// nothing more: the launch is the fake launcher's.
type startsAny struct{ spec.Runtime }

func (startsAny) Start(s spec.StartSpec) (spec.Command, error) {
	return spec.Command{Argv: []string{"agent", s.Agent}}, nil
}

func (startsAny) Resume(_ spec.SessionRef, s spec.StartSpec) (spec.Command, error) {
	return spec.Command{Argv: []string{"agent", s.Agent}}, nil
}

// launchingOn is Apply's deps over l, seats the launch's room check (nil
// for none), each ledger line kept in lines.
func launchingOn(l *fakelauncher.Launcher, seats func(context.Context, plan.Agent, plan.Action) error, lines *[]spec.LedgerLine) plan.Deps {
	n := 0
	return plan.Deps{Launcher: l, Runtime: startsAny{}, NoTrust: true, Seats: seats,
		Spec: func(_ context.Context, a plan.Agent) (spec.StartSpec, error) {
			return spec.StartSpec{Project: "acme", Agent: a.Name, Kind: a.Kind, Dir: "/w/" + a.Name}, nil
		},
		NewID: func() (string, error) { n++; return "id-" + string(rune('a'+n)), nil },
		Now:   func() time.Time { return time.Unix(1_800_000_000, 0) },
		Log:   func(_ context.Context, l spec.LedgerLine) error { *lines = append(*lines, l); return nil }}
}

// The Engine's kept state says there is room: one of the cap's three runs,
// as the rows and the world they vouch for count it, so a send says
// builder-2 starts and the plan admits it. By its launch the launcher holds
// three of the project's sessions (two started by hand, or by a fleet
// round the Engine has not been told of yet). The launch lists the
// launcher again, finds the cap reached, and launches nothing: the start is
// queued on the cap, and its line says what was read and when. A list that
// can't be read refuses the launch (R4). The control is the same launch
// trusting the kept state, with no read at the launch, which starts a
// fourth session past the cap.
//
// What it costs when this fails: a send that planned from the Engine's
// kept state starts an agent past the cap, the share or a kind's max, on a
// count only the launcher could have corrected.
func TestALaunchReadsTheRoomAgainWhateverTheKeptStateSaid(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	at := time.Unix(1_800_000_000, 0).UTC()
	reg := new(contract.Registry).MustAdd(guard.NameCap, guard.Cap{Max: 3}).
		MustAdd(guard.NameShare, guard.Share{Cap: 3, Shares: map[string]float64{"core": 1}}).
		MustAdd(guard.NameKind, guard.KindMax{})
	agents := []plan.Agent{{Name: "hub", Kind: "lead", Team: "core"}, {Name: "builder-2", Kind: "builder", Team: "core"}}

	kept := Snapshot{At: at, Fleet: contract.Fleet{Running: 1, ByTeam: map[string]int{"core": 1}, ByKind: map[string]int{"lead": 1}}}
	rows := []spec.AgentState{{Agent: "hub", State: spec.AgentRunning, Since: at.Add(-time.Hour)}, {Agent: "builder-2", State: spec.AgentStopped, Since: at.Add(-time.Hour)}}
	if !Vouched(kept, rows) {
		t.Fatal("the rows do not vouch for the kept world, so the test does not start from the kept state")
	}
	if first, _ := contract.Check(ctx, reg, contract.Start{Project: "acme", Agent: "builder-2", Kind: "builder", Team: "core", Fleet: &kept.Fleet}); first != nil {
		t.Fatalf("the kept state has no room for builder-2 (%s), so the test does not test a launch it admitted", first.Reason)
	}
	p := plan.Plan{Project: "acme", Actions: []plan.Action{{Do: plan.Start, Agent: "builder-2", Reason: "a note waits for it"}}}

	full := func() *fakelauncher.Launcher {
		l := fakelauncher.New()
		for _, name := range []string{"hub", "builder-1", "builder-3"} {
			l.Hold("acme", name)
		}
		l.Hold("other", "builder-9") // another project's: not the project's room
		return l
	}
	crew := func(l *fakelauncher.Launcher) *Crew {
		return &Crew{Roster: &formation.Formation{Project: "acme"}, Launcher: l, Agents: agents}
	}

	l := full()
	var lines []spec.LedgerLine
	res := plan.Apply(ctx, p, agents, nil, launchingOn(l, crew(l).Seats(reg), &lines))
	if l.Started["builder-2"].Argv != nil {
		t.Fatalf("builder-2 was launched with the launcher holding the cap: calls %v", l.Calls)
	}
	const want = "cap 3 reached (3 running), read again from the launcher as the start launched"
	if len(res) != 1 || res[0].Err != want {
		t.Errorf("the launch answered %+v, want its refusal %q", res, want)
	}
	if len(lines) != 1 || lines[0].Action != spec.LedgerQueued || lines[0].Agent != "builder-2" || lines[0].Reason != want {
		t.Errorf("logged %+v, want builder-2 queued saying %q", lines, want)
	}

	l = full()
	l.Fail["list"] = errors.New("no server running on /tmp/tmux-501/default")
	lines = nil
	res = plan.Apply(ctx, p, agents, nil, launchingOn(l, crew(l).Seats(reg), &lines))
	if l.Started["builder-2"].Argv != nil || len(res) != 1 || !strings.Contains(res[0].Err, "could not read the fleet's room as builder-2 launched") ||
		!strings.Contains(res[0].Err, "no server running") {
		t.Errorf("an unread list launched, or said %+v (calls %v)", res, l.Calls)
	}

	l = fakelauncher.New()
	l.Hold("acme", "hub")
	lines = nil
	res = plan.Apply(ctx, p, agents, nil, launchingOn(l, crew(l).Seats(reg), &lines))
	if l.Started["builder-2"].Argv == nil || len(res) != 1 || res[0].Err != "" {
		t.Errorf("with room at the launch builder-2 was not launched: %+v (calls %v)", res, l.Calls)
	}

	// the control: the launch trusts the kept state
	l = full()
	lines = nil
	plan.Apply(ctx, p, agents, nil, launchingOn(l, nil, &lines))
	if l.Started["builder-2"].Argv == nil {
		t.Errorf("a launch with no room check did not launch, so the test above proves nothing of the check: calls %v", l.Calls)
	}
}

// The launch's count is a round's: a session whose process exited is not
// counted, the agent launching is left out, and each is counted by its
// team and kind, so the share and a kind's max refuse as the plan would.
// It costs one List: a session's state is asked again only where the
// plan's read found it dead, and one started again since counts.
//
// What it costs when this fails: the launch refuses a start a round would
// admit (a dead pane counted, or the agent's own old pane), or admits one
// past a team's share or a kind's max.
func TestALaunchCountsTheRoomAsARoundDoes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	agents := []plan.Agent{
		{Name: "hub", Kind: "lead", Team: "core"}, {Name: "builder-1", Kind: "builder", Team: "core"},
		{Name: "builder-2", Kind: "builder", Team: "core", Effective: roster.Effective{Limits: roster.Limits{KindMax: 2}}}, {Name: "fixer", Kind: "fixer", Team: "data"},
	}
	l := fakelauncher.New()
	for _, name := range []string{"hub", "builder-1", "builder-2", "fixer"} {
		l.Hold("acme", name)
	}
	gone := l.Hold("acme", "gone")
	l.Exit("acme", "gone", 1)
	again := l.Hold("acme", "restarted")
	c := &Crew{Roster: &formation.Formation{Project: "acme"}, Launcher: l, Agents: agents}
	c.World.Observed = map[string]plan.Observed{"gone": {Handle: gone, Dead: true}, "restarted": {Handle: again, Dead: true}, "hub": {Handle: l.Hold("acme", "hub"), Held: true}}
	l.Calls = nil
	f, err := c.liveFleet(ctx, "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if f.Running != 4 || f.ByTeam["core"] != 2 || f.ByTeam["data"] != 1 || f.ByKind["builder"] != 1 || f.ByKind["gone"] != 0 || f.ByKind["restarted"] != 1 {
		t.Errorf("counted %+v, want 4 running: core 2, data 1, one builder, the one started again, the exited one left out", f)
	}
	// the launch's cost: one List, and a State only for each the read found dead
	if strings.Join(l.Calls, "; ") != "list acme; state gone; state restarted" {
		t.Errorf("the launch's count called %v, want one list and the two the read found dead", l.Calls)
	}
	share := new(contract.Registry).MustAdd(guard.NameCap, guard.Cap{Max: 10}).
		MustAdd(guard.NameShare, guard.Share{Cap: 10, Shares: map[string]float64{"core": 0.2, "data": 0.8}})
	var room *plan.RoomRefusal
	if err := c.Seats(share)(ctx, agents[2], plan.Action{}); !errors.As(err, &room) || room.Guard != spec.GuardShare {
		t.Errorf("team core runs 2 of its 2 seats besides builder-2: got %v, want a refusal by the share", err)
	}
	l.Gone("acme", "builder-1")
	kind := new(contract.Registry).MustAdd(guard.NameCap, guard.Cap{Max: 10}).MustAdd(guard.NameKind, guard.KindMax{})
	if err := c.Seats(kind)(ctx, agents[2], plan.Action{}); err != nil {
		t.Errorf("one builder of max 2 runs besides builder-2: got %v", err)
	}
	l.Hold("acme", "builder-1")
	l.Hold("acme", "builder-4")
	c.Agents = append(c.Agents, plan.Agent{Name: "builder-4", Kind: "builder", Team: "core"})
	if err := c.Seats(kind)(ctx, agents[2], plan.Action{}); !errors.As(err, &room) || room.Guard != spec.GuardKind {
		t.Errorf("two builders of max 2 run besides builder-2: got %v, want a refusal by the kind's max", err)
	}
}

// A send takes a kept world older than KeptYoung, up to KeptStill, only
// where the Engine's agent rows vouch for it: no row came to its state
// after the world was read, and as many run as it counts. A row that
// moved, a count that differs, or rows that can't be read leave the world
// to its age, and a young world asks no rows at all.
//
// What it costs when this fails: a send plans from a world a start, park
// or close since has changed, and says an agent starts that is queued, or
// is queued when there is room; or every send asks the Engine for rows it
// does not need.
func TestASendTakesAnOlderKeptWorldOnlyWhereTheRowsVouchForIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	at := time.Unix(1_800_000_000, 0).UTC()
	s := Snapshot{At: at, Fleet: contract.Fleet{Running: 1}}
	still := []spec.AgentState{{Agent: "hub", State: spec.AgentRunning, Since: at.Add(-time.Minute)}, {Agent: "builder-2", State: spec.AgentParked, Since: at}}
	asked := 0
	crew := func(rows []spec.AgentState, err error) *Crew {
		return &Crew{AgentRows: func(context.Context) ([]spec.AgentState, error) { asked++; return rows, err }}
	}
	if reach, vouched := crew(still, nil).keptReach(ctx, s, at.Add(40*time.Second)); reach != KeptStill || !vouched {
		t.Errorf("a 40s old world the rows vouch for reaches %s (vouched %v), want %s", reach, vouched, KeptStill)
	}
	moved := append([]spec.AgentState{}, still...)
	moved[1].State, moved[1].Since = spec.AgentRunning, at.Add(10*time.Second)
	more := append([]spec.AgentState{}, still...)
	more = append(more, spec.AgentState{Agent: "fixer", State: spec.AgentRunning, Since: at.Add(-time.Hour)})
	for name, c := range map[string]*Crew{
		"a row that moved after it":   crew(moved, nil),
		"one more running than it":    crew(more, nil),
		"rows that can't be read":     crew(nil, errors.New("the Engine did not answer")),
		"no rows asked, as any other": {},
	} {
		if reach, vouched := c.keptReach(ctx, s, at.Add(40*time.Second)); reach != KeptYoung || vouched {
			t.Errorf("with %s a 40s old world reaches %s (vouched %v), want %s", name, reach, vouched, KeptYoung)
		}
	}
	asked = 0
	if reach, _ := crew(moved, nil).keptReach(ctx, s, at.Add(5*time.Second)); reach != KeptYoung || asked != 0 {
		t.Errorf("a young world reaches %s and asked the rows %d times, want %s and none", reach, asked, KeptYoung)
	}
}
