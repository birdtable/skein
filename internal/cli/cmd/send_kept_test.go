package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
)

// builderSession is the session builderRuns binds builder to.
const builderSession = "11111111-1111-4111-8111-111111111110"

// loopedFleet is parkRoster's project whose loop the Engine runs, with what the
// Engine answers of it, and builder bound to builderSession from source.
func loopedFleet(t *testing.T, reads engineReads, source string) (*project, *fakeDoor) {
	t.Helper()
	t.Cleanup(inbox.Register())
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	file, err := filepath.EvalSymlinks(p.file)
	if err != nil {
		t.Fatal(err)
	}
	door := &fakeDoor{upAt: 1, owned: []spec.EngineFleet{{Name: "acme", File: file}},
		applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	swap(t, &EngineReads, func(string) spec.EngineReads { return reads })
	if err := bound.Write(t.Context(), envDirs(t), spec.Binding{Project: "acme", Agent: "builder", SessionID: builderSession, Source: source, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return p, door
}

func builderRow(state string) []spec.AgentState {
	return []spec.AgentState{{Project: "acme", Agent: "builder", State: state, Since: time.Now(), Seen: time.Now()}}
}

// A send to a fleet with a loop ends while a round holds the fleet's turn:
// the note is posted, exit 0, the running agent's hook is nudged, and no
// round, Command or start was waited for.
//
// What it costs when this fails: each send waits out a round, minutes on a
// busy fleet, and is then said to be refused though its note was stored.
func TestASendIsPostedWhileARoundHoldsTheTurn(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and EngineReads
	p, door := loopedFleet(t, engineReads{rows: builderRow(spec.AgentRunning)}, "startup")
	held, ok := loop.Turn(t.Context(), "acme")
	if !ok {
		t.Fatal("no turn on a free fleet")
	}
	defer held()
	done := make(chan struct{})
	var out string
	var code int
	go func() {
		out, code = capture(t, func() int {
			return sendIn(serving(t.Context()), SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"})
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(4 * time.Second): // under [send] wait's 5 s, which a send that asks for the turn waits
		t.Fatal("the send waited for the round's turn")
	}
	if flat := strings.Join(strings.Fields(out), " "); code != 0 || !strings.Contains(flat, "done the note is posted in builder's inbox: builder runs, and its hook takes it from there") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if got := heldTexts(t, "builder"); got != "B-1 is yours" {
		t.Errorf("builder holds %q, want the note", got)
	}
	if len(door.sent) != 0 || len(p.starts()) != 0 {
		t.Errorf("the send handed on %v and started %v", door.sent, p.starts())
	}
}

// A send whose note can't be delivered yet says why and that it waits in the
// agent's inbox, and never that it was delivered.
//
// What it costs when this fails: a sender counts on a note nobody reads, or
// sends it again.
func TestASendSaysWhatItsNoteWaitsOn(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and EngineReads
	turned := func(why string) []spec.LastHook {
		at := time.Now().Add(-time.Minute)
		return []spec.LastHook{{Session: builderSession, Agent: "builder", Kind: contract.HookTurnError, Why: why, At: at, Turn: contract.HookTurnError, TurnAt: at, TurnWhy: why}}
	}
	nothing := func(*testing.T) {}
	down := builderRow(spec.AgentStopped)
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name  string
		reads engineReads
		set   func(*testing.T)
		word  string
		says  string
	}{
		{"it stands at the account dialog", engineReads{rows: builderRow(spec.AgentRunning), hooks: turned(contract.TurnAccount)}, nothing, "needs you",
			"builder does not read it until a person answers the account dialog in its session; " + contract.AccountNote},
		{"its last turn failed for another cause", engineReads{rows: builderRow(spec.AgentRunning), hooks: turned("server_error")}, nothing, "done", "its hook takes it from there"},
		{"it is stopped", engineReads{rows: down}, func(t *testing.T) {
			t.Helper()
			if err := holdsOf(envDirs(t), "acme").HoldStopped(t.Context(), []string{"builder"}, "stop --all", fleetNow()); err != nil {
				t.Fatal(err)
			}
		}, "needs you", "waits in builder's inbox; builder is not woken: held down by skein fleet stop"},
		{"it is paused", engineReads{rows: builderRow(spec.AgentParked)}, func(t *testing.T) {
			t.Helper()
			if err := holdsOf(envDirs(t), "acme").HoldParked(t.Context(), "builder", "hub", "", fleetNow()); err != nil {
				t.Fatal(err)
			}
		}, "done", "waits in builder's inbox; builder is paused, and a round of the fleet wakes it with the note"},
		{"its start is queued", engineReads{rows: down}, func(t *testing.T) {
			t.Helper()
			q := &heldfake.Queue{}
			if err := q.HoldStart(t.Context(), spec.HostQueued{Project: "acme", Machine: agentrows.Machine(), Agent: "builder", Reason: "the cap is full"}); err != nil {
				t.Fatal(err)
			}
			swap(t, &EngineHostQueue, func(string) spec.EngineHostQueue { return q })
		}, "done", "waits in builder's inbox; builder is queued: the cap is full"},
		{"the fleet's own limit holds its start", engineReads{rows: down}, func(t *testing.T) {
			t.Helper()
			if err := ledger.Append(envDirs(t), ledger.Line{Project: "acme", Agent: "builder", Action: ledger.Queued, Reason: "disk below floor"}); err != nil {
				t.Fatal(err)
			}
		}, "done", "waits in builder's inbox; builder is queued: disk below floor"},
		{"it never ran", engineReads{}, nothing, "done", "waits in builder's inbox; builder does not run, and a round of the fleet wakes it with the note"},
		{"the Engine's rows are unread", engineReads{err: spec.ErrEngineDown}, nothing, "done", "waits in builder's inbox; whether builder runs could not be read: skein-engine did not answer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, door := loopedFleet(t, c.reads, "startup")
			c.set(t)
			out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
			got, flat := ends(out), strings.Join(strings.Fields(out), " ")
			if code != 0 || len(got) != 1 || !strings.HasPrefix(got[0], c.word+" the note is posted") || !strings.Contains(flat, c.says) || strings.Contains(flat, "delivered") {
				t.Errorf("exit %d, it ends on %q, want %q and %q\n%s", code, got, c.word, c.says, out)
			}
			if len(door.sent) != 0 || heldTexts(t, "builder") != "B-1 is yours" {
				t.Errorf("the send handed on %v; builder holds %q", door.sent, heldTexts(t, "builder"))
			}
		})
	}
}

// An imported agent that is down is woken by the send itself, since a round
// leaves it to its person.
//
// What it costs when this fails: the note waits for a wake that never comes,
// and its sender is told a round brings it.
func TestASendWakesAnImportedAgentThatIsDown(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and EngineReads
	p, door := loopedFleet(t, engineReads{rows: builderRow(spec.AgentStopped)}, SourceAdopt)
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
	if code != 0 || len(door.sent) != 1 || door.sent[0].Args[argAgent] != "builder" {
		t.Errorf("exit %d, handed on %+v, want builder's release\n%s", code, door.sent, out)
	}
}

// A ticket whose state does not come is read for ticketWithin, and the note
// is stored without it, which the send says.
//
// What it costs when this fails: a slow GitHub holds every send that names a
// ticket.
func TestASendStoresItsNoteWithoutATicketThatIsSlow(t *testing.T) { //nolint:paralleltest // serial: it swaps ticketState
	p, _ := loopedFleet(t, engineReads{rows: builderRow(spec.AgentRunning)}, "startup")
	swap(t, &ticketState, func(ctx context.Context, _ string) (string, error) {
		if _, bound := ctx.Deadline(); !bound {
			t.Error("the ticket's read has no limit")
			return "open|v1", nil
		}
		<-ctx.Done()
		return "", ctx.Err()
	})
	out, code := capture(t, func() int {
		return Send(SendOptions{File: p.file, Name: "builder", Text: "https://github.com/acme/tidy/issues/7 is yours"})
	})
	if flat := strings.Join(strings.Fields(out), " "); code != 0 || !strings.Contains(flat, "a change of that ticket will not withdraw it") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if got := heldTexts(t, "builder"); !strings.Contains(got, "is yours") {
		t.Errorf("builder holds %q, want the note", got)
	}
}

// A send to several in a fleet with a loop posts to each and exits 0, and
// where one of them waits on a person the last line says not to send again.
//
// What it costs when this fails: the sender reads a red exit and sends the
// note to the whole team a second time.
func TestASendToSeveralInAFleetWithALoopPostsToEach(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and EngineReads
	p, door := loopedFleet(t, engineReads{rows: builderRow(spec.AgentStopped)}, "startup")
	two := parkRoster + "\n[[agent]]\nname = \"tester\"\nrole = \"tester\"\nrepo = \"me/acme\"\nworktree = \"tester\"\n"
	if err := os.WriteFile(p.file, []byte(two), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := holdsOf(envDirs(t), "acme").HoldStopped(t.Context(), []string{"builder"}, "stop --all", fleetNow()); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int {
		return Send(SendOptions{File: p.file, Words: []string{"builder", "tester", "the freeze is at noon"}})
	})
	flat := strings.Join(strings.Fields(out), " ")
	if code != 0 || !strings.Contains(flat, "the note is posted to each, so don't send it again: 2 of 2 agents") || strings.Contains(flat, "delivered") {
		t.Errorf("exit %d\n%s", code, out)
	}
	for _, a := range []string{"builder", "tester"} {
		if got := heldTexts(t, a); got != "the freeze is at noon" {
			t.Errorf("%s holds %q, want the note once", a, got)
		}
	}
	if len(door.sent) != 0 {
		t.Errorf("the send handed on %v", door.sent)
	}
}
