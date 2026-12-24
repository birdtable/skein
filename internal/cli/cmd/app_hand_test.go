package cmd

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/guard"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	states "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// The app acts for a person alone: in an agent's session it has no hand.
//
// What it costs when this fails: an agent starts or pauses another through a
// screen made for a person.
func TestTheAppHasNoHandInAnAgentsSession(t *testing.T) {
	t.Parallel()
	if h := handFor(&appSource{}, "builder-2", nil); h != nil {
		t.Errorf("an agent's app acts through %T", h)
	}
	if handFor(&appSource{}, "", nil) == nil {
		t.Error("a person's app has no hand")
	}
}

// skein --dry-run opens an app that changes nothing: it has no hand to run a
// command with and makes no fleet, for a person too.
//
// What it costs when this fails: a person who asked for a dry run picks a
// start or a stop in the app, and it is made (R1).
func TestTheAppUnderADryRunChangesNothing(t *testing.T) { //nolint:paralleltest // ui.Run is the run's
	was := ui.Run
	t.Cleanup(func() { ui.Run = was })
	ui.Run.DryRun = true
	if h := handFor(&appSource{}, "", nil); h != nil {
		t.Errorf("a dry run's app acts through %T", h)
	}
	if mk := makerFor(paths.Dirs{Home: "/home/me"}, nil); mk != nil {
		t.Errorf("a dry run's app makes a fleet through %T", mk)
	}
	ui.Run.DryRun = false
	if handFor(&appSource{}, "", nil) == nil || makerFor(paths.Dirs{Home: "/home/me"}, nil) == nil {
		t.Error("the app has no hand, or no maker, with no --dry-run")
	}
}

// skein --quiet carries to each command the app runs, before any --, and
// leaves the line it was handed alone.
//
// What it costs when this fails: the flag is taken and dropped, or is read as
// a job's own argument.
func TestTheAppRunsItsCommandsAsQuietAsItWasAsked(t *testing.T) { //nolint:paralleltest // ui.Run is the run's
	was := ui.Run
	t.Cleanup(func() { ui.Run = was })
	var ran []string
	h := appHand{run: func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
		ran = args
		return "", "", 0, nil
	}}
	line := []string{"stop", "--apply", "--", "web"}
	for _, c := range []struct {
		quiet bool
		want  []string
	}{{true, []string{"stop", "--apply", "--quiet", "--", "web"}}, {false, line}} {
		ui.Run.Quiet = c.quiet
		h.Run(t.Context(), line)
		if !slices.Equal(ran, c.want) || !slices.Equal(line, []string{"stop", "--apply", "--", "web"}) {
			t.Errorf("--quiet=%v ran %q from %q, want %q", c.quiet, ran, line, c.want)
		}
	}
	ui.Run.Quiet = true
	if h.Run(t.Context(), line[:2]); !slices.Equal(ran, []string{"stop", "--apply", "--quiet"}) {
		t.Errorf("--quiet with no -- ran %q", ran)
	}
}

// How a command ended is its exit and its closing line, without the word the
// line opens on; a start put in the queue is told from one that failed.
//
// What it costs when this fails: a queued start reads as a failure, a failed
// one gives no reason, or one cut off, which may have been made, reads as none.
func TestTheAppReadsHowACommandEnded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		out, errs string
		code      int
		err       error
		want      tui.Did
	}{
		{out: "  started web-lead\n\n  done       the Engine applied it\n", want: tui.Did{OK: true, Says: "the Engine applied it"}},
		{
			out: "acme   6 running\n\n  web-lead   queued: acme's share of this computer is 6 agents, and 6 are running. It starts by itself when room frees.\n\n  make room now    skein agent pause e2e   idle for 40 min\n", errs: "reason: queued · retry: no\n",
			want: tui.Did{Queued: true, Says: "web-lead is queued: acme's share of this computer is 6 agents, and 6 are running. It starts by itself when room frees."},
		},
		{
			out: "\n  refused    web-lead was not started: its folder is gone\n", code: ending.Code(ending.Refused),
			want: tui.Did{Says: "web-lead was not started: its folder is gone"},
		},
		{out: "  not ready  the Engine took this\n", code: ending.Code(ending.NotReady), want: tui.Did{Unsure: true, Says: "the Engine took this"}},
		{out: "  refused    the Engine was not stopped: the fleets changed\n", code: ending.Code(ending.NotReady), want: tui.Did{Says: "the Engine was not stopped: the fleets changed"}},
		{errs: "what runs could not be read\n", code: 1, want: tui.Did{Says: "what runs could not be read"}},
		{code: 1, want: tui.Did{Unsure: true, Says: "it said nothing of why"}},
		{code: -1, err: errors.New("it reached its time limit"), want: tui.Did{Unsure: true, Says: "skein agent start did not finish: it reached its time limit"}},
		{code: 0, err: errors.New("its output was held"), want: tui.Did{Unsure: true, Says: "skein agent start did not finish: its output was held"}},
		{out: "  started\n", code: -1, want: tui.Did{Unsure: true, Says: "skein agent start did not finish: it was ended"}},
	} {
		h := appHand{run: func(context.Context, []string, time.Duration) (string, string, int, error) {
			return c.out, c.errs, c.code, c.err
		}}
		if got := h.Run(t.Context(), []string{"agent", "start", "web-lead", "--apply"}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("exit %d, %q: %+v, not %+v", c.code, c.out+c.errs, got, c.want)
		}
	}
}

// A start's dry run that could not be read is unread with its own words, and
// what it asks is the dry run alone.
//
// What it costs when this fails: the app starts an agent on a check it never
// read (R4).
func TestAnUnreadCheckIsNeverRoom(t *testing.T) {
	t.Parallel()
	var asked []string
	h := appHand{run: func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
		asked = args
		return "\n  failed     nothing can be planned: claude's list is unread\n", "", 1, nil
	}}
	got := h.Hold(t.Context(), "acme", "web-lead")
	if got.Starts || got.Queues || got.Unread != "nothing can be planned: claude's list is unread" {
		t.Errorf("an unread check reads as %+v", got)
	}
	if want := []string{"agent", "start", "web-lead", "--fleet", "acme", "--dry-run", "--json"}; !slices.Equal(asked, want) {
		t.Errorf("the check ran %q, not %q", asked, want)
	}
}

// A start's dry run answers with the plan inside its --json object, which is
// what the app reads. One that made no plan answers with none, and the check
// is unread in the words it said on stderr, never the object's or the reason
// line's.
//
// What it costs when this fails: every start the app checks reads as unread,
// or a person is shown a brace for a reason.
func TestTheCheckReadsThePlanInTheAnswer(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		out, errs string
		code      int
		want      string // the plan's project, or the error
	}{
		{out: `{"fleet":"acme","agents":[],"plan":{"project":"acme"}}`, want: "acme"},
		{out: `{"fleet":"","agents":[]}`, errs: "\n  not ready  nothing was done: the Engine is down\n\nreason: engine_down · retry: safe\n", code: 4, want: "nothing was done: the Engine is down"},
		{out: `{"fleet":"","agents":[]}`, errs: "error: no skein.toml in this folder\nreason: not_ready · retry: no\n", code: 4, want: "no skein.toml in this folder"},
	} {
		p, err := planIn(c.out, c.errs)
		got := p.Project
		if err != nil {
			got = err.Error()
		}
		if got != c.want || (err != nil) != (c.code != 0) {
			t.Errorf("%s with %q reads as %q, want %q", c.out, c.errs, got, c.want)
		}
	}
}

// What holds a start is the limit its guard names, full, then the other of
// the fleet's cap and this computer's. Memory, which counts nothing, is its
// own reason with no limit.
//
// What it costs when this fails: the screen names a limit that isn't the one
// in the way, and a pause made for it frees nothing.
func TestAHoldNamesTheGuardAndItsLevel(t *testing.T) {
	t.Parallel()
	capped := guardcontract.Verdict{Guard: guard.NameCap, Refused: true}.At(6, 6)
	room := guardcontract.Verdict{Guard: guard.NameMachine}.At(9, 20)
	hold := func(a plan.Action) tui.Hold {
		var out tui.Hold
		a.Agent = "web-lead"
		holdOf(&out, "acme", formation.Agent{Team: "shop"}, a)
		return out
	}
	got := hold(plan.Action{Do: plan.Queued, Guard: guard.NameCap, Verdicts: []guardcontract.Verdict{capped, room}})
	want := []tui.Limit{{Guard: guard.NameCap, Of: "acme", Used: 6, Max: 6, Full: true}, {Guard: guard.NameMachine, Used: 9, Max: 20}}
	if !got.Queues || got.Starts || !slices.Equal(got.Limits, want) {
		t.Errorf("a full cap holds as %+v", got)
	}
	unread := guardcontract.Verdict{Guard: guard.NameMachine, Refused: true, Unread: true}
	if got = hold(plan.Action{Do: plan.Queued, Guard: guard.NameCap, Verdicts: []guardcontract.Verdict{capped, unread}}); len(got.Limits) != 2 || !got.Limits[1].Unread || got.Limits[1].Full {
		t.Errorf("a computer's count not read holds as %+v", got.Limits)
	}
	if got = hold(plan.Action{Do: plan.Queued, Guard: guard.NameMemory, Reason: "3 GiB free", Verdicts: []guardcontract.Verdict{room}}); len(got.Limits) != 0 || got.Why != "3 GiB free" || !got.Queues {
		t.Errorf("short of memory holds as %+v", got)
	}
	if got = hold(plan.Action{Do: plan.Resume}); !got.Starts || !got.Resumes {
		t.Errorf("a resume holds as %+v", got)
	}
	if got = hold(plan.Action{Do: plan.Refused, Reason: "unread"}); got.Starts || got.Queues || got.Why != "unread" {
		t.Errorf("a refused start holds as %+v", got)
	}
}

// The agents offered for a pause are those idle at their prompt whose pause
// frees the full limit, the shortest idle first, as the page lists them, and
// one whose time is unread last: the fleet's for a cap, the team's
// for a share, the kind's for a max. The top agent, a lead with one up under
// it, one that waits on a person and one not read are never offered.
//
// What it costs when this fails: a person pauses an agent and still finds no
// room, or a lead is closed over the agents it leads.
func TestOnlyAPauseThatMakesRoomIsOffered(t *testing.T) {
	t.Parallel()
	ago := func(mins int) *time.Time {
		at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC).Add(-time.Duration(mins) * time.Minute)
		return &at
	}
	f := &formation.Formation{Agents: []formation.Agent{
		{Name: "hub", Role: "lead"}, {Name: "web-lead", Role: "lead", Team: "web"}, {Name: "web-1", Role: "builder", Team: "web"},
		{Name: "web-2", Role: "fixer", Team: "web"}, {Name: "ops-1", Role: "fixer", Team: "ops"}, {Name: "ops-2", Role: "fixer", Team: "ops"},
		{Name: "ops-3", Role: "fixer", Team: "ops"}, {Name: "ops-4", Role: "fixer", Team: "ops"}, {Name: "web-3", Role: "fixer", Team: "web"},
	}}
	agents := []api.Agent{
		{Name: "hub", ReportsTo: "operator", State: "idle", Since: ago(500)},
		{Name: "web-lead", ReportsTo: "hub", State: "idle", Since: ago(400)},
		{Name: "ops-4", ReportsTo: "hub", State: "idle"},
		{Name: "web-1", ReportsTo: "web-lead", State: "idle", Since: ago(5)},
		{Name: "web-2", ReportsTo: "web-lead", State: "idle", Since: ago(90)},
		{Name: "ops-1", ReportsTo: "hub", State: "idle", Since: ago(30)},
		{Name: "ops-2", ReportsTo: "hub", State: "waiting on you", Since: ago(300)},
		{Name: "ops-3", ReportsTo: "hub", State: "unknown"},
		{Name: "web-3", ReportsTo: "web-lead", State: "not started"},
	}
	for by, want := range map[string]string{
		guard.NameCap: "web-1 ops-1 web-2 ops-4", guard.NameMachine: "web-1 ops-1 web-2 ops-4",
		guard.NameShare: "web-1 web-2", guard.NameKind: "ops-1 web-2 ops-4", guard.NameMemory: "", guard.NamePhase: "",
	} {
		var got []string
		for _, i := range idleFor(by, "web-3", f, agents) {
			got = append(got, i.Name)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("held by %s, %q are offered, not %q", by, got, want)
		}
	}
}

// What a stop of the Engine would pause is counted from its own dry run, which
// is all that is run; one that would pause nobody says why, and one that did
// not finish is never a count.
//
// What it costs when this fails: the app offers to pause six agents where the
// stop pauses four, and the other two are left with every tool call refused.
func TestWhatAStopWouldPauseIsItsDryRunsOwn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		out  string
		code int
		err  error
		want tui.Pausable
	}{
		{out: "  would pause      web-1  acme's, idle at its prompt: its worktree is kept\n  would pause      web-2  shop's, idle at its prompt\n  would stop       the Engine\n\n  needs you  dry run, nothing stopped\n", want: tui.Pausable{N: 2}},
		{out: "  would stop       the Engine\n\n  needs you  dry run, nothing stopped\n"},
		{
			out: "\n  refused    the Engine was not stopped, and no agent was paused: web-1 is left running: it is working\n", code: ending.Code(ending.Refused),
			want: tui.Pausable{Why: "web-1 is left running: it is working"},
		},
		{code: -1, err: errors.New("no such program"), want: tui.Pausable{Why: "who can be paused couldn't be read: no such program"}},
	} {
		var asked []string
		h := appHand{run: func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
			asked = args
			return c.out, "", c.code, c.err
		}}
		if got := h.Pausable(t.Context(), 2); !reflect.DeepEqual(got, c.want) {
			t.Errorf("exit %d, %q: %+v, not %+v", c.code, c.out, got, c.want)
		}
		if want := []string{"engine", "stop", "--pause-first", "--dry-run"}; !slices.Equal(asked, want) {
			t.Errorf("it ran %q, not the dry run %q", asked, want)
		}
	}
}

// The open agents a stop's dry run lists no park of are told by name and
// fleet, one of the same name in another fleet among them; where one could
// not be read, none is, and who is open is not read where all can be paused.
//
// What it costs when this fails: a person is told "skein can't pause 2 of
// them" and has to find out which two.
func TestAStopNamesTheAgentsItCantPause(t *testing.T) {
	t.Parallel()
	all := append(openOf("acme", []api.Agent{{Name: "web-1", Kind: "declared", State: "idle"}, {Name: "web-2", Kind: "declared", State: "working"}, {Name: "web-3", Kind: "declared", State: "stopped"}, {Name: "look", Kind: "subagent", State: "working"}}),
		openOf("shop", []api.Agent{{Name: "web-1", Kind: "declared", State: "waiting on you"}, {Name: "ops", Kind: "declared", State: "unknown"}})...)
	left := []tui.OpenAgent{{Name: "web-2", Fleet: "acme"}, {Name: "web-1", Fleet: "shop"}}
	for _, c := range []struct {
		open   int
		unread error
		want   []tui.OpenAgent
		asks   bool
	}{{3, nil, left, true}, {3, errors.New("its database is locked"), nil, true}, {1, nil, nil, false}} {
		asked := false
		h := appHand{
			run: func(context.Context, []string, time.Duration) (string, string, int, error) {
				return "  would pause      web-1  acme's, idle at its prompt\n", "", 0, nil
			},
			open: func(context.Context) ([]tui.OpenAgent, error) { asked = true; return slices.Clone(all), c.unread },
		}
		if got := h.Pausable(t.Context(), c.open); got.N != 1 || !slices.Equal(got.Left, c.want) || asked != c.asks {
			t.Errorf("%d open, unread %v: %+v, asked %v, want %v left and asked %v", c.open, c.unread, got, asked, c.want, c.asks)
		}
	}
}

// A fleet's start run by the app comes to a result for each agent, from its own
// --json answer, with why one failed from the ledger's lines since it began; its
// closing words are the last line it said, not the program's reason line.
//
// What it costs when this fails: the app says that a fleet started and not
// which of its agents didn't, or gives a reason from another day.
func TestAFleetsStartSaysWhatCameOfEachAgent(t *testing.T) {
	t.Parallel()
	var ran []string
	h := appHand{run: func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
		ran = args
		return `{"fleet":"acme","agents":[{"name":"hub","result":"not_started","reason":"start_failed"},{"name":"steward","result":"started"},{"name":"web","result":"resumed"},{"name":"e2e","result":"queued"}]}`,
			"  hub        failed\n  not all    1 of 2 started\nreason: start_failed \u00b7 retry: yes\n", 1, nil
	}}
	did := h.Run(t.Context(), []string{"fleet", "start"})
	want := []tui.AgentDid{{Agent: "hub", Result: tui.AgentFailed}, {Agent: "steward", Result: tui.AgentStarted}, {Agent: "web", Result: tui.AgentResumed}, {Agent: "e2e"}}
	if !slices.Equal(ran, []string{"fleet", "start", "--json"}) || !reflect.DeepEqual(did.Agents, want) || did.OK || strings.Contains(did.Says, "reason") {
		t.Errorf("%q came to %+v, not %+v", ran, did, want)
	}
	began := time.Now()
	whysOf(did.Agents, []ledger.Line{
		{Agent: "hub", Action: ledger.FailedAction, Reason: "start: an old one", At: began.Add(-time.Hour)},
		{Agent: "hub", Action: ledger.FailedAction, Reason: "start: no room on the disk\nat C", At: began.Add(time.Second)},
		{Agent: "hub", Action: ledger.FailedAction, Reason: "letting its hold go: gone", At: began.Add(2 * time.Second)},
		{Agent: "steward", Action: ledger.Refused, Reason: "not its", At: began.Add(time.Second)},
	}, began)
	if did.Agents[0].Why != "no room on the disk" || did.Agents[1].Why != "" {
		t.Errorf("why they failed is %+v", did.Agents)
	}
}

// A fleet's stop run by the app says who stood down, and why one stayed up, as
// the stop check answered it since the stop began. Work is read of the agents
// that run alone, and one whose folder was not read has none read.
//
// What it costs when this fails: an agent left up with unsaved work reads as
// stopped, or an unread folder as saved.
func TestAFleetsStopSaysWhoStayedUpAndWhy(t *testing.T) {
	t.Parallel()
	var ran []string
	h := appHand{run: func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
		ran = args
		return `{"fleet":"acme","agents":[{"name":"hub","result":"stopped"},{"name":"web","result":"not_stopped","reason":"unsaved_work"},{"name":"e2e","result":"not_stopped","reason":"refused"}]}`, "  refused    1 stood down clean, 2 refused\nreason: unsaved_work \u00b7 retry: no\n", 5, nil
	}}
	did := h.Run(t.Context(), []string{"fleet", "stop"})
	began := time.Now()
	lines := []ledger.Line{
		{Agent: "web", Action: ledger.RefusedStop, Reason: "refused stop: an old one", At: began.Add(-time.Hour)},
		{Agent: "web", Action: ledger.RefusedStop, Reason: "refused stop: 1 commit on main not pushed.\nmore", At: began.Add(time.Second)},
	}
	whysOf(did.Agents, lines, began)
	want := []tui.AgentDid{{Agent: "hub", Result: tui.AgentDown}, {Agent: "web", Result: tui.AgentKept, Why: "has unsaved work: 1 commit on main not pushed"}, {Agent: "e2e", Result: tui.AgentKept}}
	if !slices.Equal(ran, []string{"fleet", "stop", "--json"}) || !reflect.DeepEqual(did.Agents, want) {
		t.Errorf("%q came to %+v, not %+v", ran, did.Agents, want)
	}
	two := 2
	work := workOf([]api.Agent{
		{Name: "hub", Kind: declaredKind, State: string(states.Idle), Git: &api.Worktree{Dirty: &two}},
		{Name: "web", Kind: declaredKind, State: string(states.Idle)},
		{Name: "e2e", Kind: declaredKind, State: string(states.Exited), Git: &api.Worktree{Unpushed: &two}},
		{Name: "steward", Kind: declaredKind, State: string(states.Unknown)},
	})
	if !reflect.DeepEqual(work, []tui.Work{{Agent: "hub", Dirty: &two}, {Agent: "web"}, {Agent: "e2e", Unpushed: &two, Down: true}}) {
		t.Errorf("the work read is %+v", work)
	}
}

// A fleet's stop may take longer than the stop's own wait for its agents, and a
// start as long as any other run.
//
// What it costs when this fails: a stop that waited for a busy agent is cut off
// as it ends, and the app says it did not finish.
func TestTheAppOutwaitsAFleetsStop(t *testing.T) {
	t.Parallel()
	took := map[string]time.Duration{}
	h := appHand{run: func(_ context.Context, args []string, within time.Duration) (string, string, int, error) {
		took[args[1]] = within
		return "", "", 0, nil
	}}
	h.Run(t.Context(), names.Argv(names.Down, "acme"))
	h.Run(t.Context(), names.Argv(names.Up, "acme"))
	if took["stop"] <= DefaultStopWait || took["start"] != actWithin {
		t.Errorf("the runs may take %v, and a stop waits %v by itself", took, DefaultStopWait)
	}
}

// One agent's start answers with whether it began a conversation or went on
// with its last, and one that was queued is still told from one that failed:
// its line is on stderr beside the answer.
//
// What it costs when this fails: the app says a new conversation of an agent
// that went on with its last, or that a queued start was made.
func TestAStartSaysWhichConversationItIsIn(t *testing.T) {
	t.Parallel()
	h := func(out, errs string) appHand {
		return appHand{run: func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
			if !slices.Contains(args, "--json") {
				t.Errorf("the start ran %q, which answers for no agent", args)
			}
			return out, errs, 0, nil
		}}
	}
	line := names.Argv(names.Start, "web-lead")
	got := h(`{"fleet":"acme","agents":[{"name":"web-lead","result":"resumed"}]}`, "  resumed web-lead\n").Run(t.Context(), line)
	if !got.OK || got.Queued || len(got.Agents) != 1 || got.Agents[0].Result != tui.AgentResumed {
		t.Errorf("a resumed start reads as %+v", got)
	}
	got = h(`{"fleet":"acme","agents":[{"name":"web-lead","result":"queued","reason":"queued"}]}`, "  web-lead   queued 1st: cap 6 reached (6 running). It starts by itself when room frees.\nreason: queued\n").Run(t.Context(), line)
	if got.OK || !got.Queued || got.Says != "web-lead is queued 1st: cap 6 reached (6 running). It starts by itself when room frees." {
		t.Errorf("a queued start reads as %+v", got)
	}
}

// A stop of one agent that R3 refused tells the app why, from the line that
// says it: the lines the command ends on are for a person to type.
//
// What it costs when this fails: the app says an agent wasn't stopped, and in
// place of its unsaved work a command to send it.
func TestARefusedStopTellsTheAppWhy(t *testing.T) { //nolint:paralleltest // serial: it captures stdout
	h := appHand{run: func(context.Context, []string, time.Duration) (string, string, int, error) {
		out, code := capture(t, func() int {
			return endUnsaved("web-lead", stopOutcome{Unsaved: true, Why: "1 changed path not committed"})
		})
		return out, "reason: unsaved_work\n", code, nil
	}}
	want := tui.Did{Says: "1 changed path not committed. Nothing was touched."}
	if got := h.Run(t.Context(), names.Argv(names.Stop, "web-lead")); !reflect.DeepEqual(got, want) {
		t.Errorf("the app is told %+v, not %+v", got, want)
	}
}
