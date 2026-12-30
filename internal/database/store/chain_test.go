//go:build cgo

package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// openChained is acme's writer, its live tables made, in a state folder of
// the test's own.
func openChained(t *testing.T) *Writer {
	t.Helper()
	w, err := OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return w
}

// chainOf is every line of w's ledger, each machine's chain in seq order,
// and the ledger's chain check of them, which must find them whole.
func chainOf(t *testing.T, w *Writer) []ledger.Line {
	t.Helper()
	var b bytes.Buffer
	if err := w.LedgerLines(t.Context(), "", &b); err != nil {
		t.Fatal(err)
	}
	var out []ledger.Line
	byMachine := map[string]*bytes.Buffer{}
	for raw := range strings.SplitSeq(strings.TrimSpace(b.String()), "\n") {
		if raw == "" {
			continue
		}
		var l ledger.Line
		if err := json.Unmarshal([]byte(raw), &l); err != nil {
			t.Fatalf("a line that is not the ledger's: %s: %v", raw, err)
		}
		out = append(out, l)
		if byMachine[l.Machine] == nil {
			byMachine[l.Machine] = &bytes.Buffer{}
		}
		byMachine[l.Machine].WriteString(raw + "\n")
	}
	for machine, lines := range byMachine {
		rep, err := ledger.Verify(lines)
		if err != nil || rep.First != nil {
			t.Errorf("%s's chain checks as %+v, first break %+v (%v), want it whole", machine, rep, rep.First, err)
		}
	}
	return out
}

// said is each line's machine, seq, action and reason, one string a line.
func said(lines []ledger.Line) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.Machine+" "+itoa(l.Seq)+" "+l.Action+": "+l.Reason)
	}
	return out
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// A fleet's orchestrator that moves is a line on the chain of the machine
// it moved to, in the put's own transaction; a round that puts the same
// place again adds none. Each line is the ledger's own, its chain whole.
//
// What it costs when this fails: a fleet changes hands with nothing on its
// chain to say so, or every round adds a line until the chain is noise.
func TestAnOrchestratorThatMovesIsALineOnItsChain(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	for _, o := range []spec.Orchestrator{
		{Project: "acme", Place: spec.PlaceMachine, Machine: "box", Since: at, Protocol: 1},
		{Project: "acme", Place: spec.PlaceMachine, Machine: "box", Since: at, Protocol: 1},
		{Project: "acme", Place: spec.PlaceMachine, Machine: "box-2", Since: at.Add(time.Hour), HandedFrom: "box", Protocol: 1},
	} {
		if err := w.PutOrchestrator(t.Context(), o); err != nil {
			t.Fatal(err)
		}
	}
	got := said(chainOf(t, w))
	want := []string{"box 1 orchestrator: machine box, was none", "box-2 1 orchestrator: machine box-2, was machine box"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the chain holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A given put that changes what the fleet holds is a line on the chain of
// the machine it was given on, naming the kinds it changed; the same
// copies given again at a later time, or a kind cleared that held nothing,
// add none.
//
// What it costs when this fails: a Host's copies change with nothing on
// the chain to say so, or every round's copies add a line.
func TestAGivenChangeIsALineAndTheSameCopiesAreNone(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	limit := func(n int64, at time.Time) []spec.GivenLimit {
		return []spec.GivenLimit{{Name: "cap", Amount: n, At: at}}
	}
	for _, g := range []spec.Given{
		{Limits: limit(4, at)},
		{Limits: limit(4, at.Add(time.Minute)), Leases: []spec.GivenLease{}},
		{Limits: limit(5, at.Add(2*time.Minute)), Config: []spec.GivenConfig{{Agent: "hub", Version: "v1",
			Effective: json.RawMessage(`{"model": "opus"}`), At: at.Add(2 * time.Minute)}}},
		{Config: []spec.GivenConfig{{Agent: "hub", Version: "v1", Effective: json.RawMessage(`{"model":"opus"}`), At: at.Add(time.Hour)}}},
	} {
		if err := w.PutGiven(t.Context(), "acme", "box", g); err != nil {
			t.Fatal(err)
		}
	}
	lines := chainOf(t, w)
	got := said(lines)
	want := []string{"box 1 given: limits 1", "box 2 given: config 1, limits 1"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the chain holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(lines) == 2 && !lines[1].At.Equal(at.Add(2*time.Minute)) {
		t.Errorf("the second line is at %s, want when its rows were given", lines[1].At)
	}
}

// Writes batched into one commit chain in their order; a write that fails
// inside a batch leaves no line, and the writes after it still chain, the
// whole chain checked by the ledger's own check. A reason is redacted
// before its line is sealed.
//
// What it costs when this fails: a refused write leaves a line for an
// action that never happened, or a gap the chain check calls a break, or
// a secret in a line that is never deleted.
func TestAWriteThatFailsInABatchLeavesNoLine(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	token := "ghp_" + strings.Repeat("a1B2", 9)
	line := func(reason string, refuse bool) write {
		return func(ctx context.Context, tx *sql.Tx) error {
			if err := chainWrite(ctx, tx, "acme", spec.LedgerEntry{Machine: "box", At: at, Action: spec.LedgerGiven, Reason: reason}); err != nil {
				return err
			}
			if refuse {
				return errors.New("the row is refused")
			}
			return nil
		}
	}
	for i, err := range w.s.commit(t.Context(), []write{line("first", false), line("second", false)}) {
		if err != nil {
			t.Fatalf("the whole batch's write %d: %v", i, err)
		}
	}
	errs := w.s.commit(t.Context(), []write{line("third", false), line("refused", true), line("pushed with "+token, false)})
	if errs[0] != nil || errs[1] == nil || errs[2] != nil {
		t.Fatalf("the batch with a refusal: %v, want only the second refused", errs)
	}
	lines := chainOf(t, w)
	got := said(lines)
	want := []string{"box 1 given: first", "box 2 given: second", "box 3 given: third", "box 4 given: pushed with "}
	if len(got) != len(want) {
		t.Fatalf("the chain holds\n%s\nwant 4 lines, none for the refused write", strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("line %d is %q, want %q", i+1, got[i], want[i])
		}
	}
	if strings.Contains(got[3], token) {
		t.Errorf("the line keeps the token: %q", got[3])
	}
	if h, err := w.Head(t.Context(), "box"); err != nil || h.Seq != 4 || h.Hash != lines[3].Hash {
		t.Errorf("box's head is %+v (%v), want its fourth line's", h, err)
	}
}
