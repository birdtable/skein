package ledger

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// The log: lines come back in order, per project, a torn line is
// skipped and counted, and two writers at once never tear each other's.
// When an agent first queued survives its later queued lines and ends at
// its start.
//
// What it costs when this fails: the morning reads a night that did not
// happen, or a queue forgets who came first when skein restarts.
func TestTheRunLogKeepsEveryLineAndWhoQueuedFirst(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	at := time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if err := Append(d, Line{Project: "tidy", Agent: "b", Action: Started, Reason: strings.Repeat("x", i*20), At: at}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, l := range []Line{
		{Project: "acme", Agent: "builder", Action: Queued, Reason: "cap 1 reached", At: at},
		{Project: "acme", Agent: "builder", Action: Queued, Reason: "cap 1 reached", At: at.Add(time.Minute)},
		{Project: "acme", Agent: "lead", Action: Queued, Reason: "memory", At: at.Add(2 * time.Minute)},
		{Project: "acme", Agent: "lead", Action: Started, Reason: "declared, not running", At: at.Add(3 * time.Minute)},
	} {
		if err := Append(d, l); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := Path(d)
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(`{"schema": 1, "project": "acme", "act`)
	_ = f.Close()

	lines, bad, err := Read(d, "acme")
	if err != nil || bad != 1 || len(lines) != 4 || lines[0].Reason != "cap 1 reached" {
		t.Fatalf("%v bad %d %+v", err, bad, lines)
	}
	all, _, _ := Read(d, "")
	if len(all) != 54 {
		t.Errorf("every project: %d", len(all))
	}
	since := QueuedSince(lines)
	if !since["builder"].Equal(at) || len(since) != 1 {
		t.Errorf("%v", since)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 || filepath.Base(p) != FileName {
		t.Errorf("%v %v", st, err)
	}
}

// A line too long to be a sentence is refused, and a log not yet written
// reads as empty.
func TestARunLogNotWrittenIsEmpty(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	if l, bad, err := Read(d, "acme"); err != nil || bad != 0 || l != nil {
		t.Errorf("%v %d %v", l, bad, err)
	}
	if err := Append(d, Line{Project: "acme", Reason: strings.Repeat("y", MaxLine)}); err == nil {
		t.Error("a huge line was written")
	}
}

// verified is whether every line of lines is the chain Seal made: its
// digest and hash recomputed from the line as read, and its prev_hash the
// line before's hash (Genesis for the first).
func verified(t *testing.T, lines []Line) bool {
	t.Helper()
	prev := Genesis
	for i, l := range lines {
		s, err := Seal(l.PrevHash, l)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if l.PrevHash != prev || s.PayloadDigest != l.PayloadDigest || s.Hash != l.Hash {
			return false
		}
		prev = l.Hash
	}
	return true
}

// #1628 (#276): a ledger line names the work item a dispatch carried, the
// issue in its ticket field, and the field is inside the chain's hashed
// payload. A line with one round-trips through Append and Read and its
// chain verifies; a line written before the field was, with no ticket key
// at all, still verifies under it; and a ticket changed after the line
// was sealed breaks its chain.
//
// What it costs when this fails: a run or a send cannot say which issue it
// was started for, an old ledger reads as tampered after an upgrade, or a
// line's work item can be rewritten and the chain still checks out.
func TestLineWorkItem(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	at := time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC)
	old, err := Seal(Genesis, Line{Schema: Schema, At: at, Project: "acme", Agent: "builder-2", Action: Started, Reason: "the roster", Machine: "box", Seq: 1})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"ticket"`) {
		t.Fatalf("a line with no work item writes a ticket key: %s", b)
	}
	if err := os.WriteFile(filepath.Join(d.State, FileName), append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Append(d, Line{Project: "acme", Agent: "builder-2", Action: Sent, Reason: "a note", By: "hub", Ticket: "acme/tidy#15", Machine: "box", At: at}); err != nil {
		t.Fatal(err)
	}
	lines, bad, err := Read(d, "acme")
	if err != nil || bad != 0 || len(lines) != 2 {
		t.Fatalf("read back: %d lines, %d bad, %v", len(lines), bad, err)
	}
	if lines[0].Ticket != "" || lines[1].Ticket != "acme/tidy#15" {
		t.Errorf("the work items read back: %q and %q", lines[0].Ticket, lines[1].Ticket)
	}
	if !verified(t, lines) {
		t.Fatalf("the chain of an old line and a line with a work item does not verify: %+v", lines)
	}
	changed := slices.Clone(lines)
	changed[1].Ticket = "acme/tidy#16"
	if verified(t, changed) {
		t.Error("a work item changed after its line was sealed still verifies: the ticket is not in the hashed payload")
	}
}
