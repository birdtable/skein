package cmd

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// keepsRoster is a lead and three on-demand seats, each with its folder.
const keepsRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 8

[send]
wait = "300ms"

[agents]
hub = { kind = "lead", start = "on-demand", repo = "me/acme" }
builder-1 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
builder-2 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
builder-3 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
`

// landed is a note that points at a pull request already merged when it is
// sent, the way a lead's batch after a drain does: every ticket reads closed.
func landed(t *testing.T) *project {
	t.Helper()
	p := newProject(t, keepsRoster)
	for _, a := range []string{"hub", "builder-1", "builder-2", "builder-3"} {
		p.worktree(t, a)
	}
	dryRun(t, false)
	swap(t, &deliveredWithin, 0)
	swap(t, &ticketState, func(context.Context, string) (string, error) { return "closed|v1", nil })
	return p
}

// noneDropped fails for each dropped line in acme's ledger.
func noneDropped(t *testing.T) {
	t.Helper()
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		if l.Action == ledger.Dropped {
			t.Errorf("a note was dropped unread: %+v", l)
		}
	}
}

// A batch of sends to several seats in one go, each note pointing at a
// pull request that had landed before it was sent, leaves every note with
// its seat: held in its inbox or handed to the start that woke it, and none
// dropped, and no send says nothing is held.
//
// What it costs when this fails: a lead's batch after a drain is reported
// delivered, "nothing is held", and two of five seats never hear of their
// next ticket.
func TestABatchOfSendsToSeveralSeatsLeavesEachNoteWithItsSeat(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, deliveredWithin and ticketState, the package's own
	p := landed(t)
	seats := []string{"builder-1", "builder-2", "builder-3"}
	for _, s := range seats {
		out, code := capture(t, func() int {
			return Send(SendOptions{File: p.file, Name: s, Text: "https://github.com/acme/tidy/pull/7 landed; " + s + " takes the next"})
		})
		if code != 0 || strings.Contains(out, "nothing is held") || strings.Contains(out, "dropped") {
			t.Errorf("the send to %s: exit %d\n%s", s, code, out)
		}
	}
	noneDropped(t)
	for _, s := range seats {
		n, err := inbox.Pending(envDirs(t), "acme", s)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 && !slices.ContainsFunc(p.starts(), func(c string) bool { return strings.Contains(c, s) }) {
			t.Errorf("%s's note is neither held nor handed to its start: starts %v", s, p.starts())
		}
	}
}

// A send while a round holds the fleet's turn past [send] wait leaves its
// note held and says where it waits; a release once the turn is free
// delivers it, and drops nothing, its ticket closed or not.
//
// What it costs when this fails: a note sent during a busy round is lost
// between the send and the round, and the sender is told it was delivered.
func TestASendRacingARoundKeepsItsNoteUntilAReleaseDeliversIt(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, serving and ticketState, the package's own
	p := landed(t)
	serving.Store(true)
	t.Cleanup(func() { serving.Store(false) })
	held, ok := loop.Turn(t.Context(), "acme")
	if !ok {
		t.Fatal("no turn on a free fleet")
	}
	done := make(chan struct{})
	var out string
	var code int
	go func() {
		out, code = capture(t, func() int {
			return Send(SendOptions{File: p.file, Name: "builder-2", Text: "https://github.com/acme/tidy/pull/7 landed; yours next"})
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the send waited out the round")
	}
	held()
	if code != ending.Code(ending.Busy) || !strings.Contains(strings.Join(strings.Fields(out), " "), "waits in its inbox") {
		t.Fatalf("the send under a held turn: exit %d\n%s", code, out)
	}
	if n, err := inbox.Pending(envDirs(t), "acme", "builder-2"); err != nil || n != 1 {
		t.Fatalf("held for builder-2 after the send: %d, %v; want its note", n, err)
	}
	out, code = capture(t, func() int { return Release(ReleaseOptions{File: p.file, Name: "builder-2"}) })
	if code != 0 || strings.Contains(out, "nothing is held") {
		t.Errorf("the release once the turn is free: exit %d\n%s", code, out)
	}
	noneDropped(t)
}

// A note of 1,400, 4,000 or 16,000 characters is never reported delivered
// and lost: sent as the text it is refused at once with the usage exit, nothing posted,
// the refusal saying to split it or put it in a file the agent reads; sent
// with --body-file it is posted as a pointer, and the file keeps every
// character.
//
// What it costs when this fails: a long brief is reported delivered, the
// agent reads its first thousand characters and works from them.
func TestALongNoteIsRefusedOrKeptWholeNeverCutAndCalledDelivered(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, deliveredWithin and ticketState, the package's own
	p := landed(t)
	dir := isolate.TempDir(t)
	for i, n := range []int{1400, 4000, 16000} {
		seat := []string{"builder-1", "builder-2", "builder-3"}[i]
		text := "brief for " + seat + ": " + strings.Repeat("0123456789", n/10)[:n]
		out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: seat, Text: text}) })
		if code != ending.Code(ending.Usage) || !strings.Contains(out, "Split it, or put the text in a file the agent reads") || strings.Contains(out, "posted to") {
			t.Errorf("%d characters as text: exit %d\n%s", n, code, out)
		}
		if held, err := inbox.Pending(envDirs(t), "acme", seat); err != nil || held != 0 {
			t.Errorf("%d characters as text left %d notes held for %s (%v)", n, held, seat, err)
		}
		file := filepath.Join(dir, seat+".md")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		out, code = capture(t, func() int { return Send(SendOptions{File: p.file, Name: seat, BodyFile: file}) })
		if code != 0 {
			t.Fatalf("%d characters by --body-file: exit %d\n%s", n, code, out)
		}
		notes, _, err := inbox.Held(envDirs(t), "acme", seat)
		if err != nil || len(notes) > 1 || (len(notes) == 1 && (len(notes[0].Text) > inbox.MaxText || !strings.Contains(notes[0].Text, "is in "))) {
			t.Fatalf("%d characters by --body-file left %+v (%v), want its pointer note or none", n, notes, err)
		}
		if !strings.Contains(out, "posted to "+seat+"'s inbox") {
			t.Errorf("%d characters by --body-file: the send does not say it posted a note:\n%s", n, out)
		}
		kept, err := inbox.BodyPath(envDirs(t), "acme", seat, inbox.BodyID(text))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(kept); err != nil || string(got) != text {
			t.Errorf("%d characters by --body-file: the kept file holds %d bytes (%v), want all of them", n, len(got), err)
		}
	}
}

// An agent's seventh skein send to one seat in the window is posted and
// wakes nothing, its ledger line saying it was held past message_max; at the
// ceiling a send is refused and posts nothing. The count is the one a
// SendMessage meets.
//
// What it costs when this fails: the command is the way round the note
// limit, and every note an agent in a loop sends wakes its receiver.
func TestAnAgentsSendMeetsTheNoteLimit(t *testing.T) { //nolint:paralleltest // serial: it sets the acting caller and swaps EngineKept and the dry run, the package's own
	p := landed(t)
	act.Store(&acting{agent: "hub", project: "acme"}) // the caller, as a Command's in the worker: an agent, not the operator
	t.Cleanup(func() { act.Store(nil) })
	kept := &contract.Kept{}
	swap(t, &EngineKept, func(string) spec.EngineKept { return kept })
	count := func(n int) {
		for range n {
			if _, err := kept.CountSend(t.Context(), spec.SendCount{Project: "acme", Agent: "hub", To: "builder-1", At: fleetNow(), Window: config.DefaultMessageWindow, Limit: config.DefaultMessageCeiling}); err != nil {
				t.Fatal(err)
			}
		}
	}
	count(config.DefaultMessageMax)
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder-1", Text: "the seventh"}) })
	if code != 0 || !strings.Contains(out, "held for builder-1: you are past message_max") {
		t.Fatalf("the seventh send: exit %d\n%s", code, out)
	}
	if notes, n, err := inbox.Held(envDirs(t), "acme", "builder-1"); err != nil || n != 1 || notes[0].Text != "the seventh" {
		t.Fatalf("builder-1's inbox: %d %+v %v", n, notes, err)
	}
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil || !slices.ContainsFunc(ls, func(l ledger.Line) bool {
		return l.Action == ledger.Sent && l.Agent == "builder-1" && strings.Contains(l.Reason, "held from skein send past message_max")
	}) || slices.ContainsFunc(ls, func(l ledger.Line) bool { return l.Agent == "builder-1" && l.Action != ledger.Sent }) {
		t.Errorf("the ledger after a held send: %+v %v", ls, err)
	}
	count(config.DefaultMessageCeiling)
	out, code = capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder-1", Text: "the thirty-first"}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "Nothing was posted") {
		t.Errorf("the send at the ceiling: exit %d\n%s", code, out)
	}
	if _, n, _ := inbox.Held(envDirs(t), "acme", "builder-1"); n != 1 {
		t.Errorf("builder-1 holds %d notes after a refused send, want the one held", n)
	}
}
