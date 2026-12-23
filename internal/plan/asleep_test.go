package plan

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
)

// A held agent idle at least its idle_timeout, as Claude's own record
// dates it, is stood down: asked and held asleep in one round, closed in a
// later one once it has settled, or its pane closed once its process
// ended. Nothing else is: not one idle less long, never one with
// idle_timeout never or unset, never one adopted, never one a start names,
// never one whose idle start is unread or whose list is unread, never one
// at the account's limit, whose turn would end on it again, and never
// one whose last stand-down was refused over unsaved work since it went idle.
//
// What it costs when this fails: idle_timeout is a knob that turns nothing,
// and an idle agent holds its seat, its memory and its account all night;
// or the other way, the hub, or an agent with unsaved work, is put down.
func TestAnIdleAgentIsStoodDownAtItsIdleTimeout(t *testing.T) {
	ctx := context.Background()
	b1 := agent("builder-1", "builder", "", "hub", 0, 0)
	b1.Effective.IdleTimeout = "30m"
	idle := Observed{Held: true, State: contract.Idle, Session: "s1", IdleSince: t0.Add(-31 * time.Minute)}
	plan := func(a Agent, o Observed, noList string) Action {
		t.Helper()
		p := Make(ctx, World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: o}, NoList: noList}, guards(9), t0)
		if len(p.Actions) != 1 {
			t.Fatalf("%d actions: %s", len(p.Actions), actions(p))
		}
		return p.Actions[0]
	}
	with := func(f func(*Agent, *Observed)) (Agent, Observed) {
		a, o := b1, idle
		f(&a, &o)
		return a, o
	}

	if act := plan(b1, idle, ""); act.Do != Sleep || !strings.Contains(act.Reason, "idle 31m0s, past its idle_timeout of 30m") {
		t.Errorf("idle 31m of 30m: %s %q", act.Do, act.Reason)
	}
	for why, f := range map[string]func(*Agent, *Observed){
		"idle 29m":               func(_ *Agent, o *Observed) { o.IdleSince = t0.Add(-29 * time.Minute) },
		"idle_timeout never":     func(a *Agent, _ *Observed) { a.Effective.IdleTimeout = "never" },
		"idle_timeout unset":     func(a *Agent, _ *Observed) { a.Effective.IdleTimeout = "" },
		"adopted":                func(a *Agent, _ *Observed) { a.Adopted = true },
		"working":                func(_ *Agent, o *Observed) { o.State = contract.Working },
		"waiting on you":         func(_ *Agent, o *Observed) { o.State = contract.WaitingOnYou },
		"unknown":                func(_ *Agent, o *Observed) { o.State = contract.Unknown },
		"idle since unread":      func(_ *Agent, o *Observed) { o.IdleSince = time.Time{} },
		"refused since idle":     func(_ *Agent, o *Observed) { o.StoodDownRefused = true },
		"asked, not yet settled": func(a *Agent, _ *Observed) { a.Asleep = true },
		"named by a start":       func(a *Agent, _ *Observed) { a.Named = true },
		"at the account's limit": func(_ *Agent, o *Observed) { o.Limited = true },
	} {
		a, o := with(f)
		if act := plan(a, o, ""); act.Do != Leave {
			t.Errorf("%s: %s %q", why, act.Do, act.Reason)
		}
	}
	if act := plan(b1, idle, "claude agents --json: exit 1"); act.Do != Leave {
		t.Errorf("list unread: %s %q", act.Do, act.Reason)
	}

	a, o := with(func(a *Agent, o *Observed) { a.Asleep, o.Settled = true, true })
	if act := plan(a, o, ""); act.Do != Sleep || !strings.Contains(act.Reason, "R3") {
		t.Errorf("asked and settled: %s %q", act.Do, act.Reason)
	}
	a, o = with(func(a *Agent, o *Observed) { a.Asleep, *o = true, Observed{Dead: true, State: contract.Exited} })
	if act := plan(a, o, ""); act.Do != Sleep {
		t.Errorf("asleep, its process ended: %s %q", act.Do, act.Reason)
	}
	for _, st := range []contract.State{contract.Exited, contract.NotStarted, contract.StoppedUnexpectedly} {
		a, o := with(func(a *Agent, o *Observed) {
			a.Asleep, a.OnDemand, *o = true, true, Observed{State: st, Session: "s1", Conversation: spec.Yes}
		})
		if act := plan(a, o, ""); act.Do != Leave || act.Reason != AsleepNote {
			t.Errorf("asleep and down, %s: %s %q", st, act.Do, act.Reason)
		}
	}
}

// An asleep hold is the watch's, not a person's: up, which
// lets every person's stop go, leaves it, and start NAME lets it go.
//
// What it costs when this fails: the next up wakes every agent the
// night's watch put to sleep.
func TestUpLeavesAnAgentAsleep(t *testing.T) {
	holds := HoldsIn(&holdfake.Holds{}, "acme")
	if err := holds.HoldStopped(t.Context(), []string{"hub"}, "stop", t0); err != nil {
		t.Fatal(err)
	}
	if err := holds.HoldAsleep(t.Context(), "builder-1", t0); err != nil {
		t.Fatal(err)
	}
	if h, err := holds.ReadStopped(); err != nil || h["builder-1"].Reason != Asleep || h["hub"].Reason != "" {
		t.Fatalf("%+v %v", h, err)
	}
	if out, err := holds.ReleaseStopped(t.Context(), nil); err != nil || !slices.Equal(out, []string{"hub"}) {
		t.Errorf("up: %v %v", out, err)
	}
	if out, err := holds.ReleaseStopped(t.Context(), []string{"builder-1"}); err != nil || !slices.Equal(out, []string{"builder-1"}) {
		t.Errorf("start builder-1: %v %v", out, err)
	}
}

// Apply hands a sleep to Deps.Sleep, logs its failure, and wakes
// nothing for it.
//
// What it costs when this fails: a planned sleep does nothing, and says
// nothing of why.
func TestApplyHandsASleepToItsDep(t *testing.T) {
	b1, b2 := agent("builder-1", "builder", "", "", 0, 0), agent("builder-2", "builder", "", "", 1, 0)
	b2.Asleep = true
	var slept, woke []string
	var logged []string
	d := Deps{
		Sleep: func(_ context.Context, a Agent, _ Action, _ Observed) (string, error) {
			slept = append(slept, a.Name)
			return "", errors.New("no session id")
		},
		Woke: func(_ context.Context, a Agent) error { woke = append(woke, a.Name); return nil },
		Log: func(_ context.Context, l spec.LedgerLine) error {
			logged = append(logged, l.Action+" "+l.Reason)
			return nil
		},
	}
	p := Plan{Project: "acme", Actions: []Action{{Agent: "builder-1", Do: Sleep}}}
	res := Apply(context.Background(), p, []Agent{b1, b2}, nil, d)
	if !slices.Equal(slept, []string{"builder-1"}) || len(res) != 1 || res[0].Err != "no session id" {
		t.Errorf("sleep: %v %+v", slept, res)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "sleep: no session id") {
		t.Errorf("logged: %q", logged)
	}
	if len(woke) != 0 {
		t.Errorf("woke on a sleep: %v", woke)
	}
}

// A dead pane of an on-demand agent, or one asleep, is closed and the
// agent left down, however its process ended: /exit, or a kill with a
// conversation to resume. Only skein agent start starts it.
//
// What it costs when this fails: every round restarts an agent nobody asked
// for, and sleep wakes it a round after it was put down.
func TestADeadPaneOfAnOnDemandAgentIsClosedNotRestarted(t *testing.T) {
	ctx := context.Background()
	for _, o := range []Observed{
		{Dead: true, Exit: new(0), State: contract.Exited, Session: "s1", Conversation: spec.Yes},
		{Dead: true, Exit: new(137), State: contract.StoppedUnexpectedly, Session: "s1", Conversation: spec.Yes},
	} {
		for _, asleep := range []bool{false, true} {
			a := agent("builder-1", "builder", "", "", 0, 0)
			a.OnDemand, a.Asleep = true, asleep
			p := Make(ctx, World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: o}}, guards(9), t0)
			if got := actions(p); got != "sleep builder-1" || !strings.Contains(p.Actions[0].Reason, "leaves it down") {
				t.Errorf("exit %d, asleep %v: %s %q", *o.Exit, asleep, got, p.Actions[0].Reason)
			}
			a.OnDemand, a.Asleep = false, false // skein agent start
			if got := actions(Make(ctx, World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: o}}, guards(9), t0)); got != "restart builder-1" {
				t.Errorf("exit %d, skein agent start: %s", *o.Exit, got)
			}
		}
	}
}

// From a live check: the close of an agent a stop holds
// down, refused over unsaved work and settled clean since, is the person's
// stop, so it is never kept up as a top agent or as a lead with an agent
// running under it, as an idle_timeout stand-down is.
//
// What it costs when this fails: a person stops the hub or a lead, saves
// its work after the refusal, and it runs on, held down and never closed.
func TestAStopHeldAgentThatSettledIsClosedEvenWhenKept(t *testing.T) {
	ctx := context.Background()
	held := Observed{Held: true, State: contract.Idle, Session: "s", IdleSince: t0.Add(-time.Minute), Refusal: true, Settled: true}
	hub, lead, b := agent("hub", "lead", "", "", 0, 0), agent("lead-a", "lead", "", "hub", 1, 0), agent("builder-1", "builder", "", "lead-a", 2, 0)
	for _, c := range []struct {
		name   string
		stop   string
		agents []Agent
	}{
		{"a top agent", "hub", []Agent{hub}},
		{"a lead with an agent running under it", "lead-a", []Agent{hub, lead, b}},
	} {
		obs := map[string]Observed{}
		for i, a := range c.agents {
			obs[a.Name] = Observed{Held: true, State: contract.Working, Session: "w"}
			if a.Name == c.stop {
				c.agents[i].Stopped = "skein agent stop"
				obs[a.Name] = held
			}
		}
		p := Make(ctx, World{Project: "acme", Agents: c.agents, Observed: obs}, guards(9), t0)
		i := slices.IndexFunc(p.Actions, func(a Action) bool { return a.Agent == c.stop })
		if i < 0 || p.Actions[i].Do != Sleep {
			t.Errorf("%s: %s", c.name, actions(p))
		}
	}
}

// An on-demand agent whose pane is dead because the host rebooted is
// restarted, its conversation resumed where the rule allows. An exit or a
// kill with no reboot since still leaves it down, and a boot time or
// an end that could not be read never reads as a crash.
//
// What it costs when this fails: after a host crash the first plan sleeps
// every on-demand agent the crash killed, and each stays down until a
// person starts it by hand.
func TestADeadPaneAfterAHostRebootIsARestartNotASleep(t *testing.T) {
	ctx := context.Background()
	ranAt := t0.Add(-4 * time.Hour)
	dead := Observed{Dead: true, State: contract.StoppedUnexpectedly, Session: "s1", Conversation: spec.Yes, RanAt: ranAt, EndSeen: spec.No}
	for _, c := range []struct {
		name       string
		boot       time.Time
		unread     string
		o          func(Observed) Observed
		want, why  string
		wantThen   string
		notWanting string
	}{
		{name: "rebooted after its last start", boot: ranAt.Add(4 * time.Minute), o: func(o Observed) Observed { return o },
			want: "restart lead-1", why: "the host rebooted at 22:04Z after its last start at 22:00Z, with no end recorded: a crash", wantThen: Resume},
		{name: "no reboot since", boot: ranAt.Add(-time.Hour), o: func(o Observed) Observed { return o },
			want: "sleep lead-1", why: "leaves it down", notWanting: "crash"},
		{name: "boot time unread", unread: "kern.boottime: not read", o: func(o Observed) Observed { return o },
			want: "sleep lead-1", why: "boot time unread", notWanting: "a crash,"},
		{name: "the runtime saw it end", boot: ranAt.Add(4 * time.Minute), o: func(o Observed) Observed { o.EndSeen = spec.Yes; return o },
			want: "sleep lead-1", why: "leaves it down", notWanting: "a crash,"},
		{name: "the spool unread", boot: ranAt.Add(4 * time.Minute), o: func(o Observed) Observed { o.EndSeen = spec.Unread; return o },
			want: "sleep lead-1", why: "leaves it down", notWanting: "a crash,"},
		{name: "stopped by a line of skein's", boot: ranAt.Add(4 * time.Minute), o: func(o Observed) Observed { o.RanAt = time.Time{}; return o },
			want: "sleep lead-1", why: "leaves it down", notWanting: "a crash,"},
	} {
		a := agent("lead-1", "lead", "", "", 0, 0)
		a.OnDemand = true
		p := Make(ctx, World{Project: "acme", Agents: []Agent{a}, Boot: c.boot, BootUnread: c.unread,
			Observed: map[string]Observed{a.Name: c.o(dead)}}, guards(9), t0)
		if got := actions(p); got != c.want || p.Actions[0].Then != c.wantThen || !strings.Contains(p.Actions[0].Reason, c.why) ||
			c.notWanting != "" && strings.Contains(p.Actions[0].Reason, c.notWanting) {
			t.Errorf("%s: %s then %q, %q", c.name, actions(p), p.Actions[0].Then, p.Actions[0].Reason)
		}
	}
}

// A start of the fleet asks back the agents a stop of the Engine parked, and
// lets go of no other park. Asked back, the hold stands until a start goes
// through, and a person's stop made meanwhile is kept.
//
// What it costs when this fails: after a stop of the Engine nobody comes back
// but one by one, or an agent a lead put away for its room runs again.
func TestAFleetsStartAsksBackWhatAnEngineStopParked(t *testing.T) {
	t.Parallel()
	holds := HoldsIn(&holdfake.Holds{}, "acme")
	for name, whom := range map[string]string{"hub": EngineStop, "builder-1": EngineStop, "builder-2": "", "scout": "made room: hub"} {
		if err := holds.HoldParked(t.Context(), name, "operator", whom, t0); err != nil {
			t.Fatal(err)
		}
	}
	if can, err := holds.Liftable(nil); err != nil || !slices.Equal(can, []string{"builder-1", "hub"}) {
		t.Errorf("a fleet's start would lift %v, %v", can, err)
	}
	if out, err := holds.AskBack(t.Context(), []string{"hub", "scout"}); err != nil || !slices.Equal(out, []string{"hub"}) {
		t.Errorf("asked back of hub and scout: %v, %v", out, err)
	}
	if out, err := holds.AskBack(t.Context(), nil); err != nil || !slices.Equal(out, []string{"builder-1"}) {
		t.Errorf("asked back of the rest: %v, %v", out, err)
	}
	if out, err := holds.ReleaseStopped(t.Context(), nil); err != nil || len(out) != 0 {
		t.Errorf("the start let go of %v, %v", out, err)
	}
	h, err := holds.ReadStopped()
	if err != nil {
		t.Fatal(err)
	}
	for name, whom := range map[string]string{"hub": AskedBack, "builder-1": AskedBack, "builder-2": "", "scout": "made room: hub"} {
		if got := h[name]; got.Reason != Parked || got.For != whom || !got.At.Equal(t0) {
			t.Errorf("%s: held %+v, want parked for %q since then", name, got, whom)
		}
	}
	if note := HoldNote(h["hub"], "hub"); strings.Contains(note, AskedBack) || !strings.Contains(note, "starts by itself once it can") {
		t.Errorf("status says %q", note)
	}
	if note := HoldNote(Stop{Reason: Parked, For: EngineStop}, "hub"); strings.Contains(note, EngineStop) || !strings.Contains(note, "skein fleet start starts it with its fleet") {
		t.Errorf("status says %q", note)
	}
}
