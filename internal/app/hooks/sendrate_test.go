package hooks_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// rateOf is hub's skein agent send to to in w, on w's count.
func rateOf(t *testing.T, w *msgWorld, to string) hooks.SendRate {
	t.Helper()
	p, err := w.d.Load("acme")
	if err != nil {
		t.Fatal(err)
	}
	return hooks.SendRate{Project: "acme", From: "hub", To: to, Tree: p.Tree, At: w.d.Now(), Sends: w.d.Sends}
}

// skein agent send meets the note limit on the count SendMessage keeps, both
// ways: sends by the tool count against the command's, and the command's
// against the tool's. Past message_max a note is held, written to the
// ledger and waking nothing; at the ceiling it is refused, so nothing is
// posted.
//
// What it costs when this fails: an agent in a loop sends by the command
// what the tool would have held, each note wakes its receiver, and a night
// of 1,500 notes is 1,500 turns.
func TestSkeinSendMeetsTheNoteLimit(t *testing.T) {
	t.Parallel()
	t.Run("the tool's sends count against the command", toolCountsAgainstCommand)
	t.Run("the command's sends count against the tool", commandCountsAgainstTool)
	t.Run("a held note is the ledger's line", heldIsTheLedgersLine)
	t.Run("what is not counted", notCounted)
}

func toolCountsAgainstCommand(t *testing.T) {
	t.Parallel()
	w := newMsgWorld(t)
	for i := range roster.DefaultMessageMax / 2 {
		if why := hooks.Messages(send("nobody", "ack "+strconv.Itoa(i)), w.d); why != "" {
			t.Fatalf("message %d was denied: %q", i, why)
		}
	}
	for i := roster.DefaultMessageMax / 2; i < roster.DefaultMessageMax; i++ {
		if v := rateOf(t, w, "nobody").Count(t.Context()); v != (hooks.RateVerdict{}) {
			t.Fatalf("note %d under the limit: %+v", i, v)
		}
	}
	v := rateOf(t, w, "nobody").Count(t.Context())
	if !v.Held || v.Refused != "" || !strings.HasPrefix(v.Said, "held for nobody: you are past message_max") {
		t.Fatalf("the seventh note: %+v", v)
	}
	for i := roster.DefaultMessageMax + 1; i < roster.DefaultMessageCeiling; i++ {
		if v := rateOf(t, w, "nobody").Count(t.Context()); !v.Held {
			t.Fatalf("note %d, past the limit and under the ceiling: %+v", i+1, v)
		}
	}
	v = rateOf(t, w, "nobody").Count(t.Context())
	if v.Held || !strings.HasPrefix(v.Refused, "stopped: you sent nobody 30 messages") || !strings.Contains(v.Refused, "Nothing was posted") {
		t.Errorf("the 31st note: %+v", v)
	}
}

func commandCountsAgainstTool(t *testing.T) {
	t.Parallel()
	w := newMsgWorld(t)
	for range roster.DefaultMessageMax {
		rateOf(t, w, "nobody").Count(t.Context())
	}
	if why := hooks.Messages(send("nobody", "one more"), w.d); !strings.HasPrefix(why, "batch it: one message per checkpoint") {
		t.Errorf("a SendMessage after six notes by the command: %q", why)
	}
}

func heldIsTheLedgersLine(t *testing.T) {
	t.Parallel()
	w := newMsgWorld(t)
	r := rateOf(t, w, "builder-2")
	if r.KeptHeld(t.Context(), w.d.Dirs, hooks.RateVerdict{}, "B-1 is yours", "") {
		t.Fatal("a note not held says it was")
	}
	if !r.KeptHeld(t.Context(), w.d.Dirs, hooks.RateVerdict{Held: true}, "B-1 is yours", "acme/x#1") {
		t.Fatal("a held note says it was not")
	}
	lines, _, err := ledger.Read(w.d.Dirs, "acme")
	if err != nil || len(lines) != 1 || lines[0].Action != ledger.Sent || lines[0].Agent != "builder-2" || lines[0].By != "hub" ||
		lines[0].Ticket != "acme/x#1" || !strings.Contains(lines[0].Reason, "12 characters, held from skein agent send past message_max") {
		t.Errorf("runs.jsonl: %+v %v", lines, err)
	}
}

func notCounted(t *testing.T) {
	t.Parallel()
	w := newMsgWorld(t)
	for range roster.DefaultMessageCeiling + 1 {
		person, dry := rateOf(t, w, "nobody"), rateOf(t, w, "nobody")
		person.From, dry.DryRun = formation.Operator, true
		if v := person.Count(t.Context()); v != (hooks.RateVerdict{}) {
			t.Fatalf("a person's note: %+v", v)
		}
		if v := dry.Count(t.Context()); v != (hooks.RateVerdict{}) {
			t.Fatalf("a dry run: %+v", v)
		}
	}
	if v := rateOf(t, w, "nobody").Count(t.Context()); v != (hooks.RateVerdict{}) {
		t.Errorf("an agent's first note after a person's and the dry runs: %+v", v)
	}
	down := rateOf(t, w, "nobody")
	down.Sends = &contract.Kept{Down: errors.New("the Engine did not answer")}
	if v := down.Count(t.Context()); v.Held || v.Refused != "" || !strings.Contains(v.Said, "could not be read, so the message passed: the Engine did not answer") {
		t.Errorf("an unread count: %+v", v)
	}
}
