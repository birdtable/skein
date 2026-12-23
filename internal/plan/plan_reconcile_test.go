package plan

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

var t0 = time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)

func agent(name, kind, team, parent string, i, prio int) Agent {
	return Agent{Name: name, Kind: kind, Team: team, Parent: parent, Index: i,
		Effective: config.Effective{Project: "acme", Agent: name, Kind: kind, Priority: prio, Hash: "0123456789ab"}}
}

func guards(limit int, more ...contract.Guard) *guard.Registry {
	r := new(guard.Registry)
	r.MustAdd(guard.NameCap, guard.Cap{Max: limit})
	for _, g := range more {
		r.MustAdd(g.Name(), g)
	}
	return r
}

func actions(p Plan) string {
	var out []string
	for _, a := range p.Actions {
		s := a.Do + " " + a.Agent
		if a.Position > 0 {
			s += " #" + string(rune('0'+a.Position))
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// Order: three queued agents of priorities 1, 0, 0 start in that
// order, the two zeros first-queued first, then roster order; and a child
// never starts before its parent is at its prompt, whatever its priority.
//
// What it costs when this fails: a lead waits behind builders all night,
// or a builder starts with nobody to report to.
func TestTheQueueIsPriorityThenFirstQueuedThenRoster(t *testing.T) {
	ctx := context.Background()
	w := World{Project: "acme", Fleet: contract.Fleet{}, Observed: map[string]Observed{},
		Agents: []Agent{agent("a", "builder", "", "", 0, 0), agent("b", "builder", "", "", 1, 0), agent("c", "builder", "", "", 2, 1)},
		Since:  map[string]time.Time{"b": t0, "a": t0.Add(time.Minute)}}
	p := Make(ctx, w, guards(1), t0.Add(time.Hour))
	if got := actions(p); got != "start c, queued b #1, queued a #2" {
		t.Errorf("cap 1: %s", got)
	}
	if p.Actions[1].Reason != "behind c, which does not fit yet (no backfill)" && !strings.Contains(p.Actions[1].Reason, "cap 1 reached") {
		t.Errorf("%+v", p.Actions[1])
	}
	if p.Actions[1].Since == nil || !p.Actions[1].Since.Equal(t0) {
		t.Errorf("since: %+v", p.Actions[1])
	}
	p = Make(ctx, w, guards(3), t0)
	if got := actions(p); got != "start c, start b, start a" {
		t.Errorf("cap 3: %s", got)
	}
	tree := World{Project: "acme", Observed: map[string]Observed{},
		Agents: []Agent{agent("hub", "lead", "", "", 0, 0), agent("builder", "builder", "", "hub", 1, 9)}}
	if got := actions(Make(ctx, tree, guards(5), t0)); got != "wait builder #1, start hub" {
		t.Errorf("tree: %s", got)
	}
	tree.Agents[1].Restarting = true
	if got := actions(Make(ctx, tree, guards(5), t0)); got != "start builder, start hub" {
		t.Errorf("a restart keeps its place: %s", got)
	}
	tree.Agents[1].Restarting = false
	tree.Observed["hub"] = Observed{Held: true, State: statecontract.Starting}
	if got := actions(Make(ctx, tree, guards(5), t0)); got != "leave hub, wait builder #1" {
		t.Errorf("a parent still starting: %s", got)
	}
	tree.Observed["hub"] = Observed{Held: true, State: statecontract.Idle}
	if got := actions(Make(ctx, tree, guards(5), t0)); got != "leave hub, start builder" {
		t.Errorf("a parent at its prompt: %s", got)
	}
}

// A crashed agent keeps its seat: its restart goes ahead of the starts
// queued before the crash, whatever their priority. It fails
// against the queue that ordered the restart by when it was queued.
func TestACrashedAgentKeepsItsSeat(t *testing.T) {
	ctx := context.Background()
	crash := 137
	w := World{Project: "acme", Fleet: contract.Fleet{},
		Observed: map[string]Observed{"b2": {Dead: true, Exit: &crash, Session: "s-2"}},
		Agents:   []Agent{agent("e2e", "e2e", "", "", 0, 5), agent("b1", "builder", "", "", 1, 0), agent("b2", "builder", "", "", 2, 0)},
		Since:    map[string]time.Time{"e2e": t0, "b1": t0.Add(time.Minute)}}
	p := Make(ctx, w, guards(1), t0.Add(time.Hour))
	if got := actions(p); got != "restart b2, queued e2e #1, queued b1 #2" {
		t.Errorf("cap 1 after b2 crashed: %s", got)
	}
}

// No backfill: a head held by memory holds the smaller start behind
// it, while a head held by its own team's share holds only itself.
func TestAHeadThatDoesNotFitHoldsTheRest(t *testing.T) {
	ctx := context.Background()
	mem := guard.Memory{Limits: (&roster.Memory{Available: "1G"}).Limits(),
		Read: func() spec.MemoryReading { a := int64(1<<30 + 300<<20); return machine.Info{Available: &a}.Reading() },
		Footprint: func(kind string) (int64, int, bool) {
			if kind == "lead" {
				return 600 << 20, 9000, true
			}
			return 100 << 20, 9000, true
		}}
	share := guard.Share{Cap: 4, Shares: map[string]float64{"shop": 0.25}}
	w := World{Project: "acme", Observed: map[string]Observed{}, Fleet: contract.Fleet{ByTeam: map[string]int{"shop": 1}},
		Agents: []Agent{agent("lead", "lead", "", "", 0, 1), agent("scout", "scout", "", "", 1, 0)}}
	p := Make(ctx, w, guards(4, share, mem), t0)
	if got := actions(p); got != "queued lead #1, queued scout #2" || !strings.Contains(p.Actions[0].Reason, "memory:") || !strings.Contains(p.Actions[1].Reason, "no backfill") {
		t.Errorf("memory head: %s\n%+v", got, p.Actions)
	}
	w.Agents = []Agent{agent("shop-b", "builder", "shop", "", 0, 1), agent("scout", "scout", "", "", 1, 0)}
	if got := actions(Make(ctx, w, guards(4, share, mem), t0)); got != "queued shop-b #1, start scout" {
		t.Errorf("share head: %s", got)
	}
}

// A start below the disk floor is queued, "disk below floor", and holds
// every start behind it: a full disk is the machine's, as memory
// is. A disk whose free space could not be read refuses too, failed, and
// is never counted as free. It fails against a plan with no disk
// guard, which starts both.
func TestADiskBelowTheFloorQueuesEveryStart(t *testing.T) {
	ctx := context.Background()
	read := func(r spec.DiskReading) func() spec.DiskReading { return func() spec.DiskReading { return r } }
	free := func(n int64) func() spec.DiskReading { return read(spec.DiskReading{Path: "/state", Free: &n}) }
	w := World{Project: "acme", Observed: map[string]Observed{},
		Agents: []Agent{agent("lead", "lead", "", "", 0, 1), agent("scout", "scout", "", "", 1, 0)}}
	low := guard.Disk{Limits: (roster.Machine{}).DiskLimits(), Read: free(5 << 30)}
	p := Make(ctx, w, guards(4, low), t0)
	if got := actions(p); got != "queued lead #1, queued scout #2" || !strings.Contains(p.Actions[0].Reason, "disk below floor: 5.0 GiB free on /state") ||
		p.Actions[0].Guard != guard.NameDisk || p.Actions[0].Code != ending.Code(ending.Refused) || !strings.Contains(p.Actions[1].Reason, "no backfill") {
		t.Errorf("below the floor: %s\n%+v", got, p.Actions)
	}
	unread := guard.Disk{Limits: low.Limits, Read: read(spec.DiskReading{Path: "/state", Unread: "statfs: permission denied"})}
	if p := Make(ctx, w, guards(4, unread), t0); p.Actions[0].Do != Queued || p.Actions[0].Code != ending.Code(ending.Failed) || !strings.Contains(p.Actions[0].Reason, "could not be read") {
		t.Errorf("unread: %+v", p.Actions)
	}
	room := guard.Disk{Limits: low.Limits, Read: free(40 << 30)}
	if got := actions(Make(ctx, w, guards(4, room), t0)); got != "start lead, start scout" {
		t.Errorf("above the floor: %s", got)
	}
}

// What runs is left; a dead pane is closed and resumed when it crashed,
// started fresh when it exited 0; an on-demand agent is left; an instance
// is counted and never restarted; a plan whose launcher could not be
// read is unread, with nothing to start.
func TestWhatRunsIsLeftAndADeadPaneRestarts(t *testing.T) {
	ctx := context.Background()
	zero, crash := 0, 137
	w := World{Project: "acme", Agents: []Agent{
		agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "", 1, 0), agent("b2", "builder", "", "", 2, 0),
		{Name: "rev", Kind: "reviewer", Index: 3, OnDemand: true}, {Name: "scout-1a2b", Kind: "scout", Instance: true},
		agent("b3", "builder", "", "", 4, 0)},
		Observed: map[string]Observed{
			"hub": {Held: true, State: statecontract.Idle},
			"b1":  {Dead: true, Exit: &crash, Session: "s-1"},
			"b2":  {Dead: true, Exit: &zero, Session: "s-2", Ended: EndedOwn},
			"b3":  {State: statecontract.StoppedUnexpectedly, Session: "s-3"},
		}}
	p := Make(ctx, w, guards(9), t0)
	if got := actions(p); got != "leave hub, leave rev, restart b1, restart b2, resume b3" {
		t.Fatalf("%s", got)
	}
	if p.Actions[2].Then != Resume || p.Actions[3].Then != Start || !strings.Contains(p.Actions[2].Reason, "exited 137") {
		t.Errorf("%+v", p.Actions)
	}
	if !p.Drift() || p.Count(Restart) != 2 {
		t.Error("drift")
	}
	if u := Make(ctx, World{Project: "acme", Unread: "tmux did not answer"}, guards(1), t0); u.Unread == "" || len(u.Actions) != 0 || u.Drift() {
		t.Errorf("%+v", u)
	}
	inSync := World{Project: "acme", Agents: []Agent{agent("hub", "lead", "", "", 0, 0)}, Observed: map[string]Observed{"hub": {Held: true, State: statecontract.Working}}}
	if Make(ctx, inSync, guards(1), t0).Drift() {
		t.Error("in step, and drift")
	}
}

// A session Claude lists as up, that no launcher of skein's holds
// (started by hand, in a Superset workspace or with claude --bg), is left,
// whatever state it is in, and one that has stopped is still started.
//
// What it costs when this fails: the plan starts a second claude in the
// same worktree beside it. In the second live trial a builder idle in
// claude --bg read "idle" in status while plan said "would start builder-1
// declared, not running".
func TestASessionOutsideTheLauncherIsLeft(t *testing.T) {
	ctx := context.Background()
	for _, st := range []statecontract.State{statecontract.Idle, statecontract.Working, statecontract.WaitingOnYou, statecontract.Starting, statecontract.StandingDown} {
		w := World{Project: "acme", Agents: []Agent{agent("b1", "builder", "", "", 0, 0)},
			Observed: map[string]Observed{"b1": {State: st, Session: "s-1"}}}
		p := Make(ctx, w, guards(9), t0)
		if got := actions(p); got != "leave b1" || !strings.Contains(p.Actions[0].Reason, "outside skein's launcher") {
			t.Errorf("%s: %s, %q", st, got, p.Actions[0].Reason)
		}
	}
	for _, st := range []statecontract.State{statecontract.Exited, statecontract.NotStarted, statecontract.Unknown, ""} {
		w := World{Project: "acme", Agents: []Agent{agent("b1", "builder", "", "", 0, 0)},
			Observed: map[string]Observed{"b1": {State: st}}}
		if got := actions(Make(ctx, w, guards(9), t0)); got != "start b1" {
			t.Errorf("%q: %s", st, got)
		}
	}
}

// Several sessions in an agent's folder and none bound to it is
// unknown, and any of them may be the agent, so the plan leaves it and says
// why: a start beside them would run another claude in its worktree.
//
// What it costs when this fails: up starts a second hub in a folder where
// one already runs.
func TestSeveralSessionsInAnAgentsFolderStartNothing(t *testing.T) {
	w := World{Project: "acme", Agents: []Agent{agent("b1", "builder", "", "", 0, 0)},
		Observed: map[string]Observed{"b1": {State: statecontract.Unknown, Why: "2 sessions match this agent", Several: true}}}
	p := Make(context.Background(), w, guards(9), t0)
	if got := actions(p); got != "leave b1" || !strings.Contains(p.Actions[0].Reason, "2 sessions match this agent") {
		t.Errorf("%s, %q", got, p.Actions[0].Reason)
	}
}

// An agent that runs while a second process holds its session is left,
// and its line names the second process, apart from the agent's own, so the
// lead can tell the stray from the agent.
//
// What it costs when this fails: "2 agents are named hub" costs a resend a
// night and says nothing of which one skein started.
func TestARunningAgentWithASecondProcessOnItsSessionNamesIt(t *testing.T) {
	at := time.UnixMilli(1792500000000)
	w := World{Project: "acme", Agents: []Agent{agent("b1", "builder", "", "", 0, 0)},
		Observed: map[string]Observed{"b1": {Held: true, State: statecontract.Working, OwnPID: 41, Session: "s1",
			Holding: []statecontract.Holder{{PID: 41, Started: at}, {PID: 52, Started: at.Add(time.Hour)}}}}}
	p := Make(context.Background(), w, guards(9), t0)
	const want = "running, working; its session is also held by pid 52, since 13:40Z, a process skein did not bind to it"
	if got := actions(p); got != "leave b1" || p.Actions[0].Reason != want {
		t.Errorf("%s, %q", got, p.Actions[0].Reason)
	}
}

// An adopted parent that runs outside skein's launcher is at its
// prompt when Claude's own list says so, as a held one is, so its reports
// start; one Claude lists as up that adopt did not bind still holds them,
// and so does an adopted one whose state is unknown. The adopted parent is
// left, and its line says its guards are off.
//
// What it costs when this fails: the operator's session, adopted as the
// hub, holds its whole team in the queue until it is ended.
func TestAnAdoptedParentAtItsPromptStartsItsReports(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		hub  Observed
		want string
	}{
		{Observed{Adopted: true, State: statecontract.Idle, Session: "s-1"}, "leave hub, start b1"},
		{Observed{Adopted: true, State: statecontract.Working, Session: "s-1"}, "leave hub, start b1"},
		{Observed{Adopted: true, State: statecontract.WaitingOnYou, Session: "s-1"}, "leave hub, start b1"},
		{Observed{Adopted: true, State: statecontract.Starting, Session: "s-1"}, "leave hub, wait b1 #1"},
		{Observed{Adopted: true, State: statecontract.Unknown, Session: "s-1"}, "resume hub, wait b1 #1"},
		{Observed{State: statecontract.Idle, Session: "s-1"}, "leave hub, wait b1 #1"},
	} {
		w := World{Project: "acme", Agents: []Agent{agent("hub", "lead", "", "", 0, 0), agent("b1", "builder", "", "hub", 1, 0)},
			Observed: map[string]Observed{"hub": c.hub}}
		p := Make(ctx, w, guards(9), t0)
		if got := actions(p); got != c.want {
			t.Errorf("%+v: %s, want %s", c.hub, got, c.want)
		}
		if c.hub.Adopted && c.hub.State == statecontract.Idle && p.Actions[0].Reason != "runs outside skein's launcher, idle: "+GuardsOff+"; "+GuardsOn {
			t.Errorf("the hub's line: %q", p.Actions[0].Reason)
		}
	}
}

// An adopted agent belongs to whoever adopted it, so a round of
// plan, up or the watch never starts or resumes it, whatever its state
// reads; only skein agent start, which clears Adopted for the agent it names,
// does. And an agent whose bound process may still run is left even when
// no record of it was read, never resumed beside itself.
//
// What it costs when this fails: the watch resumes the operator's live hub
// conversation in a second process, as it did when the disk filled and
// Claude's registry entry for the hub could not be read.
func TestAnAdoptedAgentIsNeverStartedByARound(t *testing.T) {
	ctx := context.Background()
	hub := agent("hub", "lead", "", "", 0, 0)
	hub.Adopted = true
	for _, o := range []Observed{
		{State: statecontract.StoppedUnexpectedly, Session: "8e849c56", Conversation: spec.Yes},
		{State: statecontract.StoppedUnexpectedly, Session: "8e849c56", Conversation: spec.No},
		{State: statecontract.Exited, Session: "8e849c56"},
		{State: statecontract.NotStarted},
		{State: statecontract.Unknown, Why: "no live session record, and its transcript was not read"},
	} {
		w := World{Project: "acme", Agents: []Agent{hub}, Observed: map[string]Observed{"hub": o}}
		p := Make(ctx, w, guards(9), t0)
		if got := actions(p); got != "leave hub" || !strings.Contains(p.Actions[0].Reason, "imported") {
			t.Errorf("%s: %s, %q", o.State, got, p.Actions[0].Reason)
		}
	}
	hub.Adopted = false // skein agent start hub
	for _, c := range []struct {
		conv spec.Tri
		want string
	}{{spec.Yes, "resume hub"}, {spec.Unread, "resume hub"}, {spec.No, "start hub"}} {
		// Status reads it exited, and its start still resumes it.
		w := World{Project: "acme", Agents: []Agent{hub},
			Observed: map[string]Observed{"hub": {State: statecontract.Exited, Session: "8e849c56", Conversation: c.conv, AdoptedDown: true}}}
		if got := actions(Make(ctx, w, guards(9), t0)); got != c.want {
			t.Errorf("skein agent start of the ended adopted hub, conversation %v: %s, want %s", c.conv, got, c.want)
		}
	}
	w := World{Project: "acme", Agents: []Agent{hub},
		Observed: map[string]Observed{"hub": {State: statecontract.StoppedUnexpectedly, Session: "8e849c56", Conversation: spec.Yes}}}
	if got := actions(Make(ctx, w, guards(9), t0)); got != "resume hub" {
		t.Errorf("skein agent start of the adopted hub: %s", got)
	}
	for _, a := range []Agent{agent("b1", "builder", "", "", 0, 0), hub} {
		w := World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: {State: statecontract.Unknown,
			Why: "its bound session 8e849c56 may still run as pid 4242", Session: "8e849c56", Conversation: spec.Yes, BoundRuns: true}}}
		p := Make(ctx, w, guards(9), t0)
		if got := actions(p); got != "leave "+a.Name || !strings.Contains(p.Actions[0].Reason, "pid 4242") {
			t.Errorf("%s, bound process running: %s, %q", a.Name, got, p.Actions[0].Reason)
		}
	}
}

// A claude that exited before its first turn (a "No, exit" at the
// trust dialog) has a minted id and no transcript, and claude --resume of
// it exits 1 at once. So only a transcript known to be absent starts it
// fresh, and one that could not be looked for still resumes.
//
// What it costs when this fails: every round resumes a conversation that
// was never had, and the agent can never start.
func TestADeadPaneWithNoConversationStartsFresh(t *testing.T) {
	ctx := context.Background()
	one := 1
	w := World{Project: "acme", Agents: []Agent{agent("hub", "lead", "", "", 0, 0)}}
	for _, c := range []struct {
		o        Observed
		do, then string
		reason   string
	}{
		{Observed{Dead: true, Handle: spec.Handle{Launcher: "tmux"}, Kept: "pane", Exit: &one, Session: "s-1", Conversation: spec.No}, Restart, Start,
			"its process exited 1, and tmux kept its pane: closes the pane; fresh: its session s-1 has no transcript to resume"},
		{Observed{Dead: true, Handle: spec.Handle{Launcher: "tmux"}, Kept: "pane", Exit: &one, Session: "s-1", Conversation: spec.Yes}, Restart, Resume,
			"its process exited 1, and tmux kept its pane: closes the pane; resume: its conversation, session s-1"},
		{Observed{Dead: true, Handle: spec.Handle{Launcher: "tmux"}, Kept: "pane", Exit: &one, Session: "s-1", Conversation: spec.Unread}, Restart, Resume,
			"its process exited 1, and tmux kept its pane: closes the pane; resume: its conversation, session s-1"},
		{Observed{State: statecontract.StoppedUnexpectedly, Session: "s-1", Conversation: spec.No}, Start, "",
			"stopped unexpectedly; fresh: its session s-1 has no transcript to resume"},
		{Observed{State: statecontract.StoppedUnexpectedly, Session: "s-1", Conversation: spec.Yes}, Resume, "",
			"stopped unexpectedly; resume: its conversation, session s-1"},
	} {
		w.Observed = map[string]Observed{"hub": c.o}
		a := Make(ctx, w, guards(9), t0).Actions[0]
		if a.Do != c.do || a.Then != c.then || a.Reason != c.reason {
			t.Errorf("%+v: %s then %q: %s", c.o, a.Do, a.Then, a.Reason)
		}
	}
}

// A dead session's restart names the launcher that kept it and what it
// kept, in that launcher's own words: tmux's pane, Superset's terminal,
// and a session for a launcher with no word of its own (G-353).
//
// What it costs when this fails: a Superset agent's restart says skein
// closes a tmux pane, and a person goes looking for one that never was.
func TestRestartNamesTheLauncher(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	one := 1
	w := World{Project: "acme", Agents: []Agent{agent("hub", "lead", "", "", 0, 0)}}
	for _, c := range []struct {
		launcher, kept, says string
	}{
		{"tmux", "pane", "its process exited 1, and tmux kept its pane: closes the pane; resume"},
		{"superset", "terminal", "its process exited 1, and superset kept its terminal: closes the terminal; resume"},
		{"claude", "", "its process exited 1, and claude kept its session: closes the session; resume"},
		{"", "", "its process exited 1, and the launcher kept its session: closes the session; resume"},
	} {
		w.Observed = map[string]Observed{"hub": {Dead: true, Handle: spec.Handle{Launcher: c.launcher}, Kept: c.kept, Exit: &one, Session: "s-1", Conversation: spec.Yes}}
		if a := Make(ctx, w, guards(9), t0).Actions[0]; a.Do != Restart || !strings.HasPrefix(a.Reason, c.says) {
			t.Errorf("%q: %s %q, want restart %q…", c.launcher, a.Do, a.Reason, c.says)
		}
	}
}

// An on-demand agent with a note held in its inbox is woken, under
// the guards, resuming its conversation where it has one; without a note
// it is left, a person's stop holds it down whatever is held for it, and
// an inbox that did not read wakes nothing. An asleep one is woken
// the same way, and one whose pane was left dead has the pane closed first:
// started again, or resumed where it has a conversation. With no note, both
// stay down.
//
// What it costs when this fails: work sent to a sleeping agent waits until
// a person starts it, a message overrides a person's stop, or a dead pane
// holds the wake off for good.
func TestANoteWakesAnOnDemandAgent(t *testing.T) {
	ctx := context.Background()
	od := func(name string, i, held int) Agent {
		a := agent(name, "builder", "", "", i, 0)
		a.OnDemand, a.Held = true, held
		return a
	}
	stopped := od("b4", 4, 1)
	stopped.Stopped = "held down by skein agent stop at 10:43"
	unread := od("b5", 5, 0)
	unread.HeldUnread = "permission denied"
	w := World{Project: "acme", Agents: []Agent{od("b1", 1, 0), od("b2", 2, 2), od("b3", 3, 1), stopped, unread},
		Observed: map[string]Observed{"b3": {State: statecontract.Exited, Session: "s-3", Conversation: spec.Yes}}}
	p := Make(ctx, w, guards(9), t0)
	if got := actions(p); got != "leave b1, leave b4, leave b5, start b2, resume b3" {
		t.Fatalf("%s", got)
	}
	if r := p.Actions[3].Reason; !strings.Contains(r, "2 notes are held in its inbox") {
		t.Errorf("the wake's reason: %s", r)
	}
	if r := p.Actions[2].Reason; !strings.Contains(r, "permission denied") {
		t.Errorf("an unread inbox: %s", r)
	}
	if q := Make(ctx, w, guards(1), t0); actions(q) != "leave b1, leave b4, leave b5, start b2, queued b3 #1" {
		t.Errorf("the cap holds a wake: %s", actions(q))
	}
	// asleep, idle_timeout put it down
	for _, o := range []Observed{
		{State: statecontract.Exited, Session: "s1", Conversation: spec.Yes},
		{Dead: true, Exit: new(0), State: statecontract.Exited, Session: "s1", Conversation: spec.Yes},
	} {
		a := agent("builder-1", "builder", "", "", 0, 0)
		a.OnDemand, a.Asleep, a.Held = true, true, 1
		p := Make(ctx, World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: o}}, guards(9), t0)
		want, then := "resume builder-1", ""
		if o.Dead {
			want, then = "restart builder-1", Resume
		}
		if got := actions(p); got != want || p.Actions[0].Then != then || !strings.Contains(p.Actions[0].Reason, "a note is held in its inbox") {
			t.Errorf("dead %v: %s then %q, %q", o.Dead, got, p.Actions[0].Then, p.Actions[0].Reason)
		}
		a.Held = 0
		p = Make(ctx, World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: o}}, guards(9), t0)
		if got := actions(p); got != map[bool]string{false: "leave builder-1", true: "sleep builder-1"}[o.Dead] {
			t.Errorf("dead %v, no note: %s", o.Dead, got)
		}
	}
}
