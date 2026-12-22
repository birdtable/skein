//go:build cgo

package store

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// viewRead is how the view's parser goes on from a file's rows.
func viewRead() spec.FactRead {
	return spec.FactRead{Format: transcript.CheckpointVersion, Steps: transcript.MaxSteps, Messages: transcript.MaxMessages}
}

// fed is one transcript the view's tests hold, parsed whole: its note, as
// the cache gives it, from its start to its checkpoint.
type fed struct {
	path  string
	note  spec.FactNote
	facts transcriptfact.Facts
}

// transcripts are the view's fixture transcripts, each with its note, on
// box.
func transcripts(t *testing.T) []fed {
	t.Helper()
	paths, _ := filepath.Glob("../../view/read/testdata/claude/projects/*/*.jsonl")
	subs, _ := filepath.Glob("../../view/read/testdata/claude/projects/*/*/subagents/*.jsonl")
	var out []fed
	for _, path := range append(paths, subs...) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		p := transcript.NewParser(path)
		p.Emit()
		_ = p.Feed(bytes.NewReader(b))
		facts := p.Facts()
		state, at, err := p.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		id := transcriptfact.Named("", path, int64(len(b)), b)
		id.Machine = "box"
		out = append(out, fed{path, spec.FactNote{ID: id, Path: path, To: at, State: state, Format: viewRead().Format, Facts: facts}, facts})
	}
	if len(out) < 3 {
		t.Fatalf("%d fixture transcripts", len(out))
	}
	return out
}

func notes(files []fed) []spec.FactNote {
	out := make([]spec.FactNote, 0, len(files))
	for _, f := range files {
		out = append(out, f.note)
	}
	return out
}

// rowCounts is how many rows each table a transcript's facts go into
// holds.
func rowCounts(t *testing.T, w *Writer) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, table := range []string{"sources", "checkpoints", "sessions", "steps", "api_calls", "tool_calls", "messages", "received",
		"backgrounds", "starts", "compactions", "failures", "session_totals", "work", "artifacts"} {
		var n int
		if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		out[table] = n
	}
	return out
}

// The view's transcripts, fed into a fleet's record in one put, are its
// rows: the same notes fed again change no row and are written as far
// already. Each file's checkpoint reads back with the Past of its rows,
// which is what fact.Fold makes of the facts the parser gave, the rule the
// index's statements are held to.
//
// What it costs when this fails: a view that reads its transcripts through
// the record shows another history than it parsed, or every read adds rows.
func TestTranscriptsFedTwiceAreOneSetOfRowsAndReadBackAsTheirFold(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	files := transcripts(t)
	round, err := w.PutFacts(t.Context(), "acme", notes(files), nil)
	if err != nil || len(round.Written) != len(files) || len(round.Refused) != 0 {
		t.Fatalf("the first put: %+v (%v), want every file written", round, err)
	}
	first := rowCounts(t, w)
	if first["api_calls"] == 0 || first["tool_calls"] == 0 || first["steps"] == 0 || first["checkpoints"] != len(files) {
		t.Fatalf("the put left %v, want calls, tool calls, steps and a checkpoint a file", first)
	}
	round, err = w.PutFacts(t.Context(), "acme", notes(files), nil)
	if err != nil || len(round.Written) != len(files) {
		t.Fatalf("the second put: %+v (%v)", round, err)
	}
	if again := rowCounts(t, w); !reflect.DeepEqual(again, first) {
		t.Errorf("the same notes again moved the rows: %v, then %v", first, again)
	}
	for _, f := range files {
		held, ok, err := w.FactsHeld(t.Context(), "acme", f.note.ID, viewRead())
		if err != nil || !ok || held.Offset != f.note.To || !bytes.Equal(held.State, f.note.State) {
			t.Errorf("%s is held at %d (%v, %v), want its checkpoint at %d", f.path, held.Offset, ok, err, f.note.To)
			continue
		}
		if want := transcriptfact.Fold(f.facts, viewRead().Steps, viewRead().Messages); !reflect.DeepEqual(held.Past, want) {
			t.Errorf("%s's past reads back\n%+v\nwant its fold\n%+v", f.path, held.Past, want)
		}
	}
}

// A note from past where the record holds its file is refused, naming
// where it holds it, and writes nothing; a checkpoint of another format is
// none, so the file is read again from its start.
//
// What it costs when this fails: a file counted read over a gap no row
// holds, or a parser resumed from a state it cannot read.
func TestANoteFromPastWhereTheFileIsHeldIsRefused(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	f := transcripts(t)[0]
	gap := f.note
	gap.From, gap.To = 100, f.note.To+100
	round, err := w.PutFacts(t.Context(), "acme", []spec.FactNote{gap}, nil)
	if err != nil || len(round.Refused) != 1 || round.Refused[0].At != 0 || len(round.Written) != 0 {
		t.Fatalf("a note from 100 of a file never read: %+v (%v), want refused at 0", round, err)
	}
	if n := rowCounts(t, w); n["api_calls"]+n["steps"]+n["checkpoints"] != 0 {
		t.Errorf("the refused note wrote %v", n)
	}
	if _, err := w.PutFacts(t.Context(), "acme", []spec.FactNote{f.note}, nil); err != nil {
		t.Fatal(err)
	}
	other := viewRead()
	other.Format++
	if _, ok, err := w.FactsHeld(t.Context(), "acme", f.note.ID, other); err != nil || ok {
		t.Errorf("a checkpoint of another format is held (%v, %v), want none", ok, err)
	}
}

// A sweep marks gone each source under its folders that its walk did not
// see, and drops its checkpoint, so the file is not resumed; the facts it
// gave stay, and a file it saw is untouched.
//
// What it costs when this fails: a transcript Claude swept is resumed from
// a checkpoint of a file that is not there, or its history goes with it.
func TestASweepMarksAFileGoneAndKeepsItsFacts(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	files := transcripts(t)
	if _, err := w.PutFacts(t.Context(), "acme", notes(files), nil); err != nil {
		t.Fatal(err)
	}
	before := rowCounts(t, w)
	kept, swept := files[0], files[1]
	under := filepath.Dir(swept.path)
	if _, err := w.PutFacts(t.Context(), "acme", nil, []spec.FactSweep{{Machine: "box", Seen: []transcriptfact.FileID{kept.note.ID},
		Under: []string{under}, At: time.Now().Add(time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := w.FactsHeld(t.Context(), "acme", swept.note.ID, viewRead()); err != nil || ok {
		t.Errorf("a swept file is still held (%v, %v)", ok, err)
	}
	if filepath.Dir(kept.path) == under {
		if _, ok, err := w.FactsHeld(t.Context(), "acme", kept.note.ID, viewRead()); err != nil || !ok {
			t.Errorf("a file the walk saw is no longer held (%v, %v)", ok, err)
		}
	}
	after := rowCounts(t, w)
	if after["api_calls"] != before["api_calls"] || after["sessions"] != before["sessions"] || after["checkpoints"] >= before["checkpoints"] {
		t.Errorf("the sweep moved the rows from %v to %v, want only checkpoints fewer", before, after)
	}
}

// The writer keeps the FactRows contract, as the Engine's client does over
// its socket.
//
// What it costs when this fails: a feeder resumes a file the record never
// held, or reads one again it holds.
func TestTheWriterKeepsTheFactRowsContract(t *testing.T) {
	t.Parallel()
	contract.FactRows(t, func(t *testing.T) spec.FactRows {
		t.Helper()
		return openChained(t)
	})
}

// TestASweepsFolderHoldsAPathHoweverItsSeparatorsAreWritten holds the
// sweep's reach to the files under its folders, the stored path and the
// folder each read as the system writes one, and to nothing beside them.
//
// What it costs when this fails: a transcript that is gone stays held at
// its last place on a system whose separator is not the one its path was
// written with, or a sweep retires a file in a folder it never walked.
func TestASweepsFolderHoldsAPathHoweverItsSeparatorsAreWritten(t *testing.T) {
	t.Parallel()
	folder := "/srv/acme/.claude"
	cases := []struct {
		path string
		want bool
	}{
		{"/srv/acme/.claude/projects/a/s.jsonl", true},
		{filepath.FromSlash("/srv/acme/.claude/projects/a/s.jsonl"), true},
		{"/srv/acme/.claude", true},
		{"/srv/acme/.claude-work/projects/a/s.jsonl", false},
		{"/srv/acme", false},
		{"", false},
	}
	for _, c := range cases {
		for _, f := range []string{folder, filepath.FromSlash(folder)} {
			if got := within(c.path, []string{f}); got != c.want {
				t.Errorf("within(%q, %q) = %v, want %v", c.path, f, got, c.want)
			}
		}
	}
	if within("/srv/acme/.claude/s.jsonl", nil) {
		t.Error("a sweep of no folder holds a path")
	}
}
