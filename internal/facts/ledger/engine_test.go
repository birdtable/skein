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
// read asks only from the last line held. Another database's chain, which
// does not hold that line, is read from its start.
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
	read := func(want string) {
		t.Helper()
		lines, bad, err := e.Lines(d, "acme")
		if err != nil || bad != 0 || reasonsOf(lines) != want {
			t.Fatalf("read %q, %d bad, %v; want %q", reasonsOf(lines), bad, err, want)
		}
	}
	add("one")
	add("two")
	read("one two")
	add("three")
	read("one two three")
	read("one two three")
	if want := []uint64{0, 1, 2}; !slices.Equal(f.asked, want) {
		t.Errorf("asked after %v, want %v", f.asked, want)
	}
	f.lines, f.chains = nil, "b"
	add("other")
	read("other")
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
		"not recorded in the ledger: skein-engine is not up",
		"not recorded in the ledger: the database is gone",
		"not recorded in the ledger: skein-engine is not up",
		"not recorded in the ledger: " + errNoFleet.Error(),
	}
	if !slices.Equal(*lost, want) {
		t.Errorf("said %q, want %q", *lost, want)
	}
}

// Each ask of the Engine for the ledger is counted, with the lines it
// handed back, so a worker's round can say what it asked: a read that holds
// the chain asks from its last line, and the line it already held comes
// back in the count.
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
	if _, _, err := e.Lines(d, "acme"); err != nil {
		t.Fatal(err)
	}
	gotAsks, gotLines := Asked()
	if gotAsks-asks != 2 || gotLines-lines != 4 {
		t.Errorf("two reads counted %d asks and %d lines, want 2 and 4: the whole chain, then its last line again", gotAsks-asks, gotLines-lines)
	}
}
