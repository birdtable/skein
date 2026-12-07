package ledger

import (
	"bytes"
	"os"
	"path/filepath"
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
	b, err := os.ReadFile(filepath.Join(d.State, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if r, err := Verify(bytes.NewReader(b)); err != nil || r.First != nil || r.Lines != 2 {
		t.Errorf("the chain the port wrote does not verify: %+v (%v)", r, err)
	}
}
