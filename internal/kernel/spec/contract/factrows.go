package contract

// The FactRows slot's suite: a fleet's record as the feeders of its files
// write it, each file moved from where the record holds it.

import (
	"bytes"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// FactRows checks spec.FactRows: a note is written and its file held at
// its end with the parser's state, and the same note put again is written
// as far already; a note from past where the file is held is refused,
// naming where; a checkpoint of another format is none; a read of where
// alone (FactRead.WhereOnly) gives the offset the whole read does, and none
// where that holds none; and a sweep whose walk did not see the file leaves
// it held no more.
func FactRows(t *testing.T, factory func(*testing.T) spec.FactRows) {
	t.Helper()
	hold(t, factory, []promise[spec.FactRows]{
		{"a note is held at its end, and put again is written as far", func(t *testing.T, r spec.FactRows) {
			t.Helper()
			for range 2 {
				if round := putFacts(t, r, []spec.FactNote{factNote(0, factEnd)}, nil); len(round.Written) != 1 || len(round.Refused) != 0 {
					t.Errorf("the note's round is %+v, want it written", round)
				}
			}
			heldAt(t, r, factRead(), factEnd)
		}},
		{"a note from past where the file is held is refused", func(t *testing.T, r spec.FactRows) {
			t.Helper()
			putFacts(t, r, []spec.FactNote{factNote(0, factEnd)}, nil)
			round := putFacts(t, r, []spec.FactNote{factNote(factEnd+10, factEnd+20)}, nil)
			if len(round.Refused) != 1 || round.Refused[0].At != factEnd || len(round.Written) != 0 {
				t.Errorf("a note from %d: %+v, want refused at %d", factEnd+10, round, factEnd)
			}
			heldAt(t, r, factRead(), factEnd)
		}},
		{"a checkpoint of another format is none", func(t *testing.T, r spec.FactRows) {
			t.Helper()
			putFacts(t, r, []spec.FactNote{factNote(0, factEnd)}, nil)
			other := factRead()
			other.Format++
			heldAt(t, r, other, -1)
		}},
		{"a read of where alone gives the offset, and none where the whole read holds none", func(t *testing.T, r spec.FactRows) {
			t.Helper()
			heldWhere(t, r, factRead(), factID(), -1)
			putFacts(t, r, []spec.FactNote{factNote(0, factEnd)}, nil)
			heldWhere(t, r, factRead(), factID(), factEnd)
			other := factRead()
			other.Format++
			heldWhere(t, r, other, factID(), -1)
			head := factHead()
			head[0]++ // written over at the same size
			over := transcriptfact.Named("", factPath, int64(len(head)), head)
			over.Machine = queuedOn
			heldWhere(t, r, factRead(), over, -1)
			short := factID()
			short.Size = factEnd - 1
			heldWhere(t, r, factRead(), short, -1)
		}},
		{"a sweep that did not see the file leaves it held no more", func(t *testing.T, r spec.FactRows) {
			t.Helper()
			putFacts(t, r, []spec.FactNote{factNote(0, factEnd)}, nil)
			putFacts(t, r, nil, []spec.FactSweep{{Machine: queuedOn, Under: []string{factHome}, At: time.Now().Add(time.Hour)}})
			heldAt(t, r, factRead(), -1)
		}},
	})
}

// The suite's file under its config home, which nothing opens, where its
// note ends, and how its parser reads.
const (
	factHome = "testdata/acme/.claude"
	factPath = factHome + "/projects/acme/s.jsonl"
	factEnd  = 120
)

// factRead is how the suite's parser goes on from a file's rows, factState
// its state, and factHead the file's bytes.
func factRead() spec.FactRead { return spec.FactRead{Format: 3, Steps: 10, Messages: 10} }

func factState() []byte { return []byte(`{"v":3}`) }

func factHead() []byte { return bytes.Repeat([]byte("{}\n"), 40) }

// factID is the suite's file, read on box.
func factID() transcriptfact.FileID {
	id := transcriptfact.Named("", factPath, int64(len(factHead())), factHead())
	id.Machine = queuedOn
	return id
}

// factNote is a note of the suite's file from from to to: a session of
// builder-2's, its prompt and its call.
func factNote(from, to int64) spec.FactNote {
	at := queuedAt
	return spec.FactNote{ID: factID(), Path: factPath, From: from, To: to, State: factState(), Format: factRead().Format,
		Facts: transcriptfact.Facts{
			Sessions: []transcriptfact.Session{{ID: "s1", Kind: transcriptfact.Main, Project: fleet, Agent: builder, StartedAt: at}},
			Prompts:  []transcriptfact.Prompt{{ID: "p1", Session: "s1", Origin: "user", At: at, Offset: from}},
			Calls: []transcriptfact.Call{{ID: "c1", Session: "s1", Prompt: "p1", Seq: 1, At: at.Add(time.Second), Model: "opus",
				In: 10, Out: 20, Offset: from + 10}},
		}}
}

func putFacts(t *testing.T, r spec.FactRows, notes []spec.FactNote, sweeps []spec.FactSweep) spec.FactRound {
	t.Helper()
	round, err := r.PutFacts(t.Context(), fleet, notes, sweeps)
	if err != nil {
		t.Fatalf("PutFacts: %v", err)
	}
	return round
}

// heldWhere checks that a read of where alone holds id at offset, not at
// all for -1.
func heldWhere(t *testing.T, r spec.FactRows, read spec.FactRead, id transcriptfact.FileID, offset int64) {
	t.Helper()
	held, ok, err := r.FactsHeld(t.Context(), fleet, id, read.WhereOnly())
	if err != nil {
		t.Fatalf("FactsHeld of where alone: %v", err)
	}
	if ok != (offset >= 0) || ok && held.Offset != offset {
		t.Errorf("a read of where alone holds the file at %d (%v), want %d", held.Offset, ok, offset)
	}
}

// heldAt checks the suite's file is held at offset with its state, or not
// held for -1.
func heldAt(t *testing.T, r spec.FactRows, read spec.FactRead, offset int64) {
	t.Helper()
	held, ok, err := r.FactsHeld(t.Context(), fleet, factID(), read)
	switch {
	case err != nil:
		t.Fatalf("FactsHeld: %v", err)
	case offset < 0 && ok:
		t.Errorf("the file is held at %d, want it not held", held.Offset)
	case offset >= 0 && (!ok || held.Offset != offset || !bytes.Equal(held.State, factState())):
		t.Errorf("the file is held at %d (%v) with %q, want at %d with %q", held.Offset, ok, held.State, offset, factState())
	}
}
