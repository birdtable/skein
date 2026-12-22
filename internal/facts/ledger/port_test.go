package ledger

import (
	"bytes"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The ledger's port appends the entry as a line of the fleet named, its
// ticket, machine and time kept, sealed onto the chain as Append seals it.
//
// What it costs when this fails: a note's line reached through the port
// loses its ticket, so a watch round cannot tell which work item it is, or the
// chain breaks where the port wrote.
func TestThePortAppendsAnEntryAsALine(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	p := Port{Dirs: d}
	for _, e := range []spec.LedgerEntry{
		{At: at, Agent: "hub", Action: spec.LedgerSent, Reason: "a note from builder-2, 5 characters", By: "builder-2", Ticket: "me/acme#12", Machine: "box"},
		{Agent: "hub", Action: spec.LedgerOutOfChain, Reason: "a note from builder-2 outside the chain and the lanes", By: "builder-2"},
	} {
		if err := p.AppendLedger(t.Context(), "acme", e); err != nil {
			t.Fatal(err)
		}
	}
	lines, bad, err := Read(d, "acme")
	if err != nil || bad != 0 || len(lines) != 2 {
		t.Fatalf("the ledger reads %d lines, %d bad (%v), want 2", len(lines), bad, err)
	}
	if l := lines[0]; l.Action != Sent || l.Ticket != "me/acme#12" || l.Machine != "box" || !l.At.Equal(at) || l.By != "builder-2" || l.Agent != "hub" {
		t.Errorf("the sent line is %+v, want hub's, by builder-2, about me/acme#12, on box at %s", l, at)
	}
	if l := lines[1]; l.Action != OutOfChain || l.At.IsZero() {
		t.Errorf("the count is %+v, want out-of-chain at the time it was written", l)
	}
	if r, err := Verify(bytes.NewReader(held(t, d))); err != nil || r.First != nil || r.Lines != 2 {
		t.Errorf("the chain the port wrote does not verify: %+v (%v)", r, err)
	}
}

// The port's book writes a whole line, a start's or a queue's, and reads it
// back as it was written: the plan writes through it and the view and the
// watch read through it, importing no facts/ledger.
//
// What it costs when this fails: a start written through the port loses its
// session or config hash, or a queued start its --fresh or --account, so the
// start that runs it later resumes the wrong conversation or account.
func TestThePortsBookKeepsAWholeLine(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 8, 23, 0, 0, 0, time.UTC)
	want := []spec.LedgerLine{
		{At: at, Project: "acme", Agent: "builder-2", Action: spec.LedgerStarted, Reason: "declared, not running", By: "operator",
			Config: "0123456789ab", Session: "11111111-1111-4111-8111-111111111111", Ticket: "me/acme#14", PastLimit: true},
		{At: at.Add(time.Minute), Project: "acme", Agent: "hub", Action: spec.LedgerQueued, Reason: "cap 1 reached", Fresh: true, Account: "auto"},
	}
	var b spec.LedgerBook = Port{Dirs: d}
	for _, l := range want {
		if err := b.WriteLine(t.Context(), l); err != nil {
			t.Fatal(err)
		}
	}
	got, bad, err := b.LedgerLines("acme")
	if err != nil || bad != 0 || len(got) != len(want) {
		t.Fatalf("the book reads %d lines, %d bad (%v), want %d", len(got), bad, err, len(want))
	}
	for i := range want {
		if !got[i].At.Equal(want[i].At) {
			t.Errorf("line %d is at %s, want %s", i, got[i].At, want[i].At)
		}
		got[i].At = want[i].At
		if got[i] != want[i] {
			t.Errorf("line %d reads %+v, want %+v", i, got[i], want[i])
		}
	}
}
