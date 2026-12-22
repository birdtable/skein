package plan

import (
	"context"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A start refused round after round for one reason writes its line once,
// though each round's Deps are new and know its held reasons only from the
// ledger, as a worker's are; a new reason writes a new line, and a refusal
// that turns into a queue's wait writes the queued line and joins the
// queue.
//
// What it costs when this fails: a fleet whose start is refused writes the
// same row every round, a line a minute in the ledger and the Engine's
// database, for as long as the reason stands.
func TestARefusedStartWritesItsLineOncePerReason(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	var queued []string
	round := func(do, reason string) {
		t.Helper()
		var lines []ledger.Line
		for _, l := range x.lines {
			lines = append(lines, ledger.Line{Agent: l.Agent, Action: l.Action, Reason: l.Reason})
		}
		d := x.deps()
		d.LastQueued = ledger.LastQueued(lines)
		d.Queue = func(_ context.Context, agent, _ string, _ bool) { queued = append(queued, agent) }
		Apply(ctx, Plan{Project: "acme", Actions: []Action{{Do: do, Agent: "b1", Reason: reason}}}, nil, nil, d)
	}
	held := func() (out []string) {
		for _, l := range x.lines {
			out = append(out, l.Action+": "+l.Reason)
		}
		return out
	}
	for range 3 {
		round(Refused, "claude's list is unread")
	}
	if got := held(); len(got) != 1 || got[0] != spec.LedgerRefused+": claude's list is unread" {
		t.Fatalf("three rounds refused for one reason wrote %q, want one line", got)
	}
	for range 2 {
		round(Blocked, "its folder is not skein's")
	}
	for range 2 {
		round(Queued, "cap 4 reached")
	}
	want := []string{spec.LedgerRefused + ": claude's list is unread", spec.LedgerBlocked + ": its folder is not skein's", spec.LedgerQueued + ": cap 4 reached"}
	if got := held(); len(got) != len(want) || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("new reasons wrote %q, want %q, a line each", got, want)
	}
	if len(queued) != 1 || queued[0] != "b1" {
		t.Errorf("joined the queue %q, want b1 once, as the refusal turned into a wait", queued)
	}
}
