package acceptance

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// noSafetyRound is the longest [sweep] every takes: no safety round comes
// within a case, so a round that runs was woken by an event.
const noSafetyRound = "every = \"1h\"\n"

// What a session tells of itself, each through its own hook, wakes a round
// of the Engine's worker for its agent, which the fleet's ledger names: its
// start, a wait on a person, its turn's end and its own end. The last leaves
// the agent down, and that round starts it again.
//
// What it costs when this fails: an agent that waits, sits at its prompt or
// is gone is seen by nobody until the safety round, minutes later.
func TestWhatASessionTellsWakesARoundOfItsAgent(t *testing.T) {
	t.Parallel()
	f := eventFleet(t, "", noSafetyRound, nil)
	for _, e := range []struct{ event, fields, kind string }{
		{"SessionStart", `"source": "startup"`, "session.start"},
		{"Notification", `"notification_type": "permission_prompt"`, "attention"},
		{"Stop", `"stop_hook_active": false`, "turn.end"},
	} {
		f.wakes(t, "changed: the session of builder-1, "+e.kind, func() { f.tells(t, "builder-1", e.event, e.fields) })
		f.quiet(t) // a round still owed takes the next event in and names its own first alone
	}
	since := f.wakes(t, "changed: the session of builder-1, session.end", func() {
		downByItself(t, f.env, "builder-1", filepath.Join(f.agents, "builder-1"))
		f.tells(t, "builder-1", "SessionEnd", `"reason": "other"`)
	})
	f.row(t, since, "builder-1 started again", startOf("builder-1"))
}

// What a person does wakes a round of the Engine's worker, which the fleet's
// ledger names: a note to an agent asleep, which starts it, a command, here
// a park, and an edit of the roster, whose round starts the agent it now
// keeps up.
//
// What it costs when this fails: a person's word to a fleet the Engine keeps
// is taken, and nothing comes of it until the safety round.
func TestWhatAPersonDoesWakesARound(t *testing.T) {
	t.Parallel()
	const asleep = `helper  = { kind = "builder", start = "on-demand", repo = "me/tidy" }`
	const scout = `scout   = { kind = "builder", start = "on-demand", repo = "me/tidy" }`
	f := eventFleet(t, asleep+"\n"+scout, noSafetyRound, nil)
	since := f.wakes(t, "changed: helper sent", func() {
		if r := f.run("agent", "send", "helper", "ticket 41 is yours", "--apply"); r.Code != 0 {
			t.Fatalf("send helper: exit %d:\n%s", r.Code, r.Out())
		}
	})
	f.row(t, since, "helper started for its note", startOf("helper"))

	f.quiet(t)
	f.wakes(t, "changed: helper parked", func() {
		if r := f.run("agent", "pause", "helper", "--apply"); r.Code != 0 {
			t.Fatalf("park helper: exit %d:\n%s", r.Code, r.Out())
		}
	})

	f.quiet(t)
	since = f.wakes(t, "changed: "+f.roster, func() {
		body := readFile(f.roster)
		up := strings.Replace(body, scout, strings.Replace(scout, `start = "on-demand", `, "", 1), 1)
		if up == body {
			t.Fatalf("the roster does not hold scout's line:\n%s", body)
		}
		writeFile(t, f.roster, up)
	})
	f.row(t, since, "scout started, which the roster now keeps up", startOf("scout"))
}

// A rule on a clock wakes a round of its own agent when it comes due, with
// nothing else happening: builder's turn ends, which starts its
// idle_timeout, and the round at its end stands builder down.
//
// What it costs when this fails: an agent done with its work holds its place
// under the cap until the safety round.
func TestATimerThatComesDueWakesARoundOfItsAgent(t *testing.T) {
	t.Parallel()
	f := eventFleet(t, "", noSafetyRound, func(dir string) {
		writeFile(t, filepath.Join(dir, "agents", "builder-1.toml"), "idle_timeout = \"15s\"\n")
	})
	defer clitest.ClaudeHooks(t, f.env, "tidy")()
	since := f.wakes(t, "changed: the session of builder-1, turn.end", func() { f.tells(t, "builder-1", "Stop", `"stop_hook_active": false`) })
	f.row(t, since, "the timer's round", func(l ledger.Line) bool {
		return l.Action == ledger.Watch && strings.Contains(l.Reason, "builder-1 reaches its idle_timeout")
	})
	f.row(t, since, "builder-1 asked to stand down", func(l ledger.Line) bool { return l.Agent == "builder-1" && l.Action == ledger.Requested })
}

// An agent's end that no event tells of, its hook silent and its process's
// end unseen, is found by the next safety round, which starts it again.
//
// What it costs when this fails: one lost event leaves an agent down for
// good, since nothing reads the fleet unless something happens.
func TestTheSafetyRoundFindsAnEndNoEventToldOf(t *testing.T) {
	t.Parallel()
	f := eventFleet(t, "", "every = \"10s\"\n", nil)
	// the stand-in's process lives on, so the system gives no notice of an end
	since := f.wakes(t, "the safety round", func() { downByItself(t, f.env, "builder-1", filepath.Join(f.agents, "builder-1")) })
	f.row(t, since, "builder-1 started again", startOf("builder-1"))
	for _, l := range f.ledger(t)[since:] {
		if startOf("builder-1")(l) {
			break
		}
		if l.Action == ledger.Watch && strings.Contains(l.Reason, "builder-1") {
			t.Errorf("an event told of builder-1's end, so the case proves nothing of the safety round: %q", l.Reason)
		}
	}
}

// startOf is whether a line is agent's start: a fresh one, or one that takes
// its conversation up again.
func startOf(agent string) func(ledger.Line) bool {
	return func(l ledger.Line) bool {
		return l.Agent == agent && (l.Action == ledger.Started || l.Action == ledger.Resumed)
	}
}

// eventsFleet is tidy, a lead and its builder up, which the Engine keeps.
type eventsFleet struct {
	env            map[string]string
	run            func(args ...string) clitest.Result
	roster, agents string
	log            func() string // the worker's log
}

// eventFleet is leadFleet with more and sweep, its lead and builder started
// by name and at their prompts, handed to the Engine, and quiet. edit, where
// it is set, changes the project's folder before anything starts.
func eventFleet(t *testing.T, more, sweep string, edit func(dir string)) eventsFleet {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	if strings.Contains(more, "scout") {
		pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "scout"))
	}
	roster, _, agents := leadFleet(t, dir, env, run, more, sweep)
	if edit != nil {
		edit(dir)
	}
	for _, a := range []string{"builder-1", "lead"} {
		if r := run("agent", "start", a, "--apply"); r.Code != 0 || !startedOrRuns(r, a) {
			t.Fatalf("start %s: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	hadATurn(t, env, "tidy", "lead", filepath.Join(agents, "lead")) // a restart of builder waits on its lead's first turn
	f := eventsFleet{env: env, run: run, roster: roster, agents: agents, log: keptByTheEngine(t, dir, env, run)}
	if !strings.Contains(sweep, "10s") {
		f.quiet(t)
	}
	return f
}

// ledger is the fleet's ledger, oldest first.
func (f eventsFleet) ledger(t *testing.T) []ledger.Line {
	t.Helper()
	var out []ledger.Line
	for _, s := range lines(enginetest.Ledger(t, f.env, "tidy")) {
		var l ledger.Line
		if err := json.Unmarshal([]byte(s), &l); err != nil {
			t.Fatalf("a ledger line that does not read: %v\n%s", err, s)
		}
		out = append(out, l)
	}
	return out
}

// quiet returns once the ledger has gained no line for longer than the gap
// the worker leaves between two rounds (plan.Gap, 5 s): a round's line names
// the first event of those it runs for, so an event told while a round is
// still owed would not be named.
func (f eventsFleet) quiet(t *testing.T) {
	t.Helper()
	const still = 8 * time.Second
	n, quiet, late := len(f.ledger(t)), time.NewTimer(still), time.After(90*time.Second)
	defer quiet.Stop()
	for {
		select {
		case <-quiet.C:
			return
		case <-late:
			t.Fatalf("the fleet is not quiet 90s on:\n%s\nthe worker:\n%s", f.said(t, 0), f.log())
		case <-time.After(200 * time.Millisecond):
		}
		if now := len(f.ledger(t)); now != n {
			n = now
			quiet.Reset(still)
		}
	}
}

// wakes does event and returns once a round for why is in the ledger, with
// how many lines the ledger held before the event.
func (f eventsFleet) wakes(t *testing.T, why string, event func()) (since int) {
	t.Helper()
	since = len(f.ledger(t))
	event()
	f.row(t, since, "a round for "+why, func(l ledger.Line) bool { return l.Action == ledger.Watch && strings.Contains(l.Reason, why) })
	return since
}

// row waits for a ledger line past the first since that is, what it is for
// in words.
func (f eventsFleet) row(t *testing.T, since int, what string, is func(ledger.Line) bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !slices.ContainsFunc(f.ledger(t)[since:], is); pauseFor(t, 200*time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the ledger holds no line of %s within a minute; it gained:\n%s\nthe worker:\n%s\nthe Engine:\n%s", what, f.said(t, since), f.log(), enginetest.Output(f.env))
		}
	}
}

// said is the ledger's lines past the first since, for a failure's text.
func (f eventsFleet) said(t *testing.T, since int) string {
	t.Helper()
	var b strings.Builder
	for _, l := range f.ledger(t)[since:] {
		fmt.Fprintf(&b, "%s %s %s: %s\n", l.At.Format(time.TimeOnly), l.Agent, l.Action, l.Reason)
	}
	return b.String()
}

// tells runs agent's own hook for event, with fields beside what each event
// holds, in the environment its start gave its session.
func (f eventsFleet) tells(t *testing.T, agent, event, fields string) {
	t.Helper()
	hook := map[string]string{"CLAUDE_PID": ""} // not the test's own session
	maps.Copy(hook, f.env)
	for line := range strings.Lines(sessionEnv(t, f.env, "tidy_"+agent)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.HasPrefix(k, "SKEIN_") {
			hook[k] = v
		}
	}
	in := fmt.Sprintf(`{"session_id": %q, "hook_event_name": %q, %s}`, launchedSession(t, f.env, "tidy", agent), event, fields)
	if r := clitest.RunStdin(t, filepath.Join(f.agents, agent), hook, in, "hook", "claude", event); r.Code != 0 {
		t.Fatalf("%s's hook for %s: exit %d:\n%s", agent, event, r.Code, r.Out())
	}
}
