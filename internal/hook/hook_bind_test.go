package hook

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/facts/inbox"
)

const bindStart = `{"hook_event_name":"SessionStart","session_id":"s-1","source":"startup"}`

// held posts a note to the fixture's agent and nudges its hook, as a send does.
func (x *fixture) held(id, text string) {
	x.t.Helper()
	if err := inbox.Post(x.t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: id, At: at, From: "hub", Text: text}); err != nil {
		x.t.Fatal(err)
	}
	if err := inbox.Nudge(x.t.Context(), x.d.Dirs, "acme", "builder-2"); err != nil {
		x.t.Fatal(err)
	}
}

// The runtime watches the agent's files once the brief's entry has
// answered, seconds after the session began. A note held after the bind's
// entry started and before that answer changes a file nobody watches, and so
// does its nudge. The bind's entry looks once the answer is out and the watch
// has had its time, so it delivers that note.
//
// What it costs when this fails: a session works its whole turn with its
// lead's note unread, 20 minutes on 23 Dec, while the lead is told that the
// hook is not loaded.
func TestANoteHeldBeforeTheWatchIsSetIsDeliveredAtTheBind(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	brief := x.d
	brief.Out, brief.Err = &bytes.Buffer{}, &bytes.Buffer{}
	polls, settled := 0, false
	x.d.AtBind = BindClock{Poll: time.Second, Settle: time.Minute, Ended: func() bool { return false }, Sleep: func(d time.Duration) {
		if d == time.Minute {
			settled = true
			return
		}
		switch polls++; polls {
		case 1:
			x.held("send-1", "take #12")
		case 3:
			brief.In = strings.NewReader(bindStart)
			Run(Runtime, EvSessionStart, "", brief)
		}
	}}
	code := x.run(EvSessionStart, WakeAtBind, bindStart)
	if code != hooks.WakeExit || !strings.Contains(x.err.String(), "take #12") {
		t.Fatalf("the note held before the watch was not delivered: exit %d, %q", code, x.err.String())
	}
	if polls != 3 || !settled {
		t.Errorf("it looked after %d polls, the watch given its time: %v; want 3, once the answer was out, and true", polls, settled)
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 0 {
		t.Errorf("%d note(s) held after the bind, want 0", n)
	}
}

// A brief's entry that is cut off leaves no answer, and an answer from the
// session's start before is not this one's: a compaction starts it again
// under its own id. The bind's entry waits its limit out and delivers what is
// held. A session that ended meanwhile takes nothing.
//
// What it costs when this fails: the session whose watch was lost is the one
// that never gets its notes, or a note is marked read by nobody.
func TestTheBindLooksAtItsLimitWhereNoAnswerComes(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, c := range []struct {
		name  string
		old   bool // the start before left its answer
		ended bool
		code  int
		left  int
	}{{"no answer", false, false, hooks.WakeExit, 0}, {"an old answer", true, false, hooks.WakeExit, 0}, {"the session ended", false, true, 0, 1}} {
		x := newFixture(t, "builder-2", "building")
		if c.old {
			if err := inbox.SaysAnswered(x.d.Dirs, "acme", "builder-2", "s-1"); err != nil {
				t.Fatal(err)
			}
			hour := time.Now().Add(-time.Hour)
			if err := os.Chtimes(filepath.Join(x.d.Dirs.State, "acme", "agents", "builder-2", "answered"), hour, hour); err != nil {
				t.Fatal(err)
			}
		}
		x.held("send-1", "take #12")
		polls := 0
		x.d.AtBind = BindClock{Poll: time.Second, Limit: 5 * time.Second, Settle: time.Minute, Ended: func() bool { return c.ended && polls >= 2 }, Sleep: func(d time.Duration) {
			if d == time.Second {
				polls++
			}
		}}
		code := x.run(EvSessionStart, WakeAtBind, bindStart)
		n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2")
		if want := map[bool]int{false: 5, true: 2}[c.ended]; code != c.code || n != c.left || polls != want {
			t.Errorf("%s: exit %d, %d held, %d polls; want %d, %d and %d", c.name, code, n, polls, c.code, c.left, want)
		}
	}
}

// The bind's entry outlives the brief's by the time it gives the watch, so
// the runtime does not cut it off before its look.
func TestTheBindsBudgetHoldsItsWait(t *testing.T) {
	t.Parallel()
	c := BindClock{Ended: func() bool { return false }}.real(Deps{})
	budget := time.Duration(budgetOf(EvSessionStart, WakeAtBind)) * time.Second
	if c.Limit != timeoutBrief*time.Second || c.Limit+c.Settle+5*time.Second > budget {
		t.Errorf("the bind waits %s and %s of a budget of %s; want the brief's budget, and 5 s left", c.Limit, c.Settle, budget)
	}
}
