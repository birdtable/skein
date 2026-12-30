package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeEngine is one fleet's chain, sealed in order, with err for every call.
type fakeEngine struct {
	lines  []Line
	err    error
	asked  []uint64 // the after of each read
	chains string   // marks the hashes of this database
}

func (f *fakeEngine) RecordLine(_ context.Context, _ string, b []byte) error {
	if f.err != nil {
		return f.err
	}
	var l Line
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	l.Seq = int64(len(f.lines) + 1)
	l.Hash = fmt.Sprintf("%s%d", f.chains, l.Seq)
	f.lines = append(f.lines, l)
	return nil
}

func (f *fakeEngine) Ledger(ctx context.Context, project, machine string, w io.Writer) error {
	return f.LedgerAfter(ctx, project, machine, 0, w)
}

func (f *fakeEngine) LedgerAfter(_ context.Context, _, machine string, after uint64, w io.Writer) error {
	if f.err != nil {
		return f.err
	}
	f.asked = append(f.asked, after)
	for _, l := range f.lines {
		if l.Machine == machine && uint64(l.Seq) > after {
			if err := json.NewEncoder(w).Encode(l); err != nil {
				return err
			}
		}
	}
	return nil
}

func engineBook(f *fakeEngine) (*Engine, *[]string) {
	lost := &[]string{}
	return &Engine{
		Records: func(string) spec.LedgerRecorder { return f },
		Reads:   func(string) spec.EngineLedger { return f },
		Machine: func() string { return "box" },
		Lost:    func(line string) { *lost = append(*lost, line) },
	}, lost
}

func reasonsOf(lines []Line) string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Reason)
	}
	return strings.Join(out, " ")
}

// A line added is sent with this machine's name and read back, and a later
// read past it asks only from the last line read. Another database's chain,
// which does not hold that line as it was read, is read from its start.
//
// What it costs when this fails: every poll of a watch is sent the whole
// ledger, or a restored database is read as the one before it.
func TestTheEngineBookReadsWhatItDoesNotHold(t *testing.T) {
	t.Parallel()
	f := &fakeEngine{chains: "a"}
	e, lost := engineBook(f)
	d := paths.Dirs{State: "state"}
	add := func(reason string) {
		t.Helper()
		if err := e.Add(t.Context(), d, Line{Schema: Schema, Project: "acme", Action: Sent, Reason: reason}); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	read := func(want string) {
		t.Helper()
		lines, total, bad, err := e.LinesAfter(d, "acme", n)
		if err != nil || bad != 0 || reasonsOf(lines) != want {
			t.Fatalf("read past %d: %q, %d bad, %v; want %q", n, reasonsOf(lines), bad, err, want)
		}
		n = total
	}
	add("one")
	add("two")
	read("one two")
	add("three")
	read("three")
	read("")
	if want := []uint64{0, 1, 2}; !slices.Equal(f.asked, want) {
		t.Errorf("asked after %v, want %v", f.asked, want)
	}
	f.lines, f.chains = nil, "b"
	add("other")
	add("and more")
	add("past three")
	add("a fourth")
	n = 3
	read("a fourth")
	if got := f.asked[len(f.asked)-2:]; !slices.Equal(got, []uint64{2, 0}) {
		t.Errorf("another chain asked after %v, want after 2, then 0: its third line is not the one read, so it is read whole", got)
	}
	if len(*lost) != 0 || f.lines[0].Machine != "box" {
		t.Errorf("lost %q, sent as %q", *lost, f.lines[0].Machine)
	}
}

// With the engine down, or the fleet not owned, a read is an error, never
// what was read before, and a line not recorded is said once for each of
// the two, in different words, until one is recorded again.
//
// What it costs when this fails: a queued start is read as never queued and
// goes ahead, or a command drops its line and nothing says so.
func TestTheEngineBookSaysWhatItCouldNotDo(t *testing.T) {
	t.Parallel()
	f := &fakeEngine{}
	e, lost := engineBook(f)
	d := paths.Dirs{State: "state"}
	line := Line{Schema: Schema, Project: "acme", Action: Sent}
	if err := e.Add(t.Context(), d, line); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Lines(d, "acme"); err != nil {
		t.Fatal(err)
	}
	for _, down := range []error{spec.ErrEngineDown, errors.New("the database is gone")} {
		f.err = down
		for range 2 {
			if err := e.Add(t.Context(), d, line); !errors.Is(err, down) {
				t.Errorf("add: %v, want %v", err, down)
			}
		}
		if got, _, err := e.Lines(d, "acme"); !errors.Is(err, down) || got != nil {
			t.Errorf("read: %d lines and %v, want none and %v", len(got), err, down)
		}
	}
	f.err = nil
	if err := e.Add(t.Context(), d, line); err != nil {
		t.Fatal(err)
	}
	f.err = spec.ErrEngineDown
	_ = e.Add(t.Context(), d, line)
	f.err = nil
	if err := e.Add(t.Context(), d, Line{Action: JobTaken}); err == nil {
		t.Error("a line of no fleet was taken")
	}
	want := []string{
		"not recorded in the history: skein-engine is not up",
		"not recorded in the history: the database is gone",
		"not recorded in the history: skein-engine is not up",
		"not recorded in the history: " + errNoFleet.Error(),
	}
	if !slices.Equal(*lost, want) {
		t.Errorf("said %q, want %q", *lost, want)
	}
}

// Each ask of the Engine for the ledger is counted, with the lines it
// handed back, so a worker's round can say what it asked: a poll past the
// last read asks from its last line, and that line comes back in the count.
//
// What it costs when this fails: a round that reads the whole ledger again
// and again reads as one that asked nothing.
func TestAskingTheEngineForTheLedgerIsCounted(t *testing.T) { //nolint:paralleltest // serial: the counts are the process's, and a parallel read would move them
	f := &fakeEngine{chains: "a"}
	e, _ := engineBook(f)
	d := paths.Dirs{State: "state"}
	for _, reason := range []string{"one", "two", "three"} {
		if err := e.Add(t.Context(), d, Line{Schema: Schema, Project: "acme", Action: Sent, Reason: reason}); err != nil {
			t.Fatal(err)
		}
	}
	asks, lines := Asked()
	if _, _, err := e.Lines(d, "acme"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := e.LinesAfter(d, "acme", 3); err != nil {
		t.Fatal(err)
	}
	gotAsks, gotLines := Asked()
	if gotAsks-asks != 2 || gotLines-lines != 4 {
		t.Errorf("a read and a poll counted %d asks and %d lines, want 2 and 4: the whole chain, then its last line again", gotAsks-asks, gotLines-lines)
	}
}

// A process told where the chain stood asks only from that line on, holds
// nothing, and learns the lines past it; a chain shorter now, or another
// that does not hold that line, is told as moved (total 0), never as
// unchanged.
//
// What it costs when this fails: a served command asks the Engine for the
// fleet's whole ledger to learn whether it moved since the worker's round,
// or plans from that round after a restore.
func TestAnAskPastAPlaceAsksOnlyFromIt(t *testing.T) {
	t.Parallel()
	f := &fakeEngine{chains: "a"}
	e, _ := engineBook(f)
	d := paths.Dirs{State: "state"}
	for _, r := range []string{"one", "two", "three", "four"} {
		if err := e.Add(t.Context(), d, Line{Schema: Schema, Project: "acme", Action: Sent, Reason: r}); err != nil {
			t.Fatal(err)
		}
	}
	tail, total, bad, err := e.LinesPast(d, "acme", 2)
	if err != nil || bad != 0 || total != 4 || reasonsOf(tail) != "three four" {
		t.Fatalf("past 2: %q, %d in all, %d bad, %v; want three four of 4", reasonsOf(tail), total, bad, err)
	}
	if !slices.Equal(f.asked, []uint64{1}) {
		t.Errorf("asked after %v, want only after 1, the line it was told of", f.asked)
	}
	if tail, total, _, err := e.LinesPast(d, "acme", 4); err != nil || total != 4 || len(tail) != 0 {
		t.Errorf("past its end: %q, %d in all, %v; want none of 4", reasonsOf(tail), total, err)
	}
	if _, total, _, err := e.LinesPast(d, "acme", 6); err != nil || total != 0 {
		t.Errorf("past a place the chain no longer reaches: %d in all, %v; want 0, moved", total, err)
	}
	f.lines, f.chains = f.lines[:1], "b"
	if _, total, _, err := e.LinesPast(d, "acme", 2); err != nil || total != 0 {
		t.Errorf("a shorter chain: %d in all, %v; want 0, moved", total, err)
	}
	if tail, total, _, err := e.LinesPast(d, "acme", 0); err != nil || total != 1 || reasonsOf(tail) != "one" {
		t.Errorf("past nothing: %q, %d in all, %v; want the one line", reasonsOf(tail), total, err)
	}
}
