//go:build cgo

package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// sealed is the ledger line of action seq on machine box in project,
// sealed onto prev as the ledger's Seal makes it, and its bytes as the file
// holds them.
func sealed(t *testing.T, project string, seq int64, action, prev string) []byte {
	t.Helper()
	return sealedOn(t, "box", project, seq, action, prev)
}

// sealedOn is sealed, on machine.
func sealedOn(t *testing.T, machine, project string, seq int64, action, prev string) []byte {
	t.Helper()
	l, err := ledger.Seal(prev, ledger.Line{
		Schema: ledger.Schema, At: time.Date(2026, 12, 7, 9, 0, int(seq), 123456789, time.UTC),
		Project: project, Agent: "builder-2", Action: action, Reason: "on the roster",
		Machine: machine, Seq: seq,
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// chain appends n lines of project to w, each sealed onto the head before
// it, and returns the last head.
func chain(t *testing.T, w *Writer, project string, n int) spec.Head {
	t.Helper()
	var h spec.Head
	for i := range n {
		prev := ledger.Genesis
		if h.Seq > 0 {
			prev = h.Hash
		}
		got, err := w.Append(t.Context(), sealed(t, project, int64(i+1), []string{"start", "park", "wake"}[i%3], prev))
		if err != nil {
			t.Fatalf("%s's line %d: %v", project, i+1, err)
		}
		h = got
	}
	return h
}

// verify is the ledger's chain check over machine box's rows in w.
func verify(t *testing.T, w *Writer) ledger.Report {
	t.Helper()
	var lines bytes.Buffer
	if err := w.LedgerLines(t.Context(), "box", &lines); err != nil {
		t.Fatal(err)
	}
	rep, err := ledger.Verify(&lines)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// Two fleets on one machine keep two chains: each fleet's database takes
// its lines as the next links of its own, says where each went, and its
// head is its own last line's. The ledger's chain check reads each fleet's
// rows as it reads the file and finds them whole, its head the database's.
//
// What it costs when this fails: a fleet's ledger is one chain with
// another's, or its rows cannot be checked as the file is.
func TestEachFleetsLedgerIsAChainOfItsOwnRows(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	heads := map[string]spec.Head{}
	for project, n := range map[string]int{"acme": 3, "tidy": 2} {
		w, err := OpenWriter(t.Context(), filepath.Join(dir, project+".duckdb"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := w.Close(); err != nil {
				t.Error(err)
			}
		}()
		h := chain(t, w, project, n)
		if h.Seq != uint64(n) || len(h.Hash) != 64 {
			t.Errorf("%s's last line went to %+v, want seq %d", project, h, n)
		}
		if got, err := w.Head(t.Context(), "box"); err != nil || got != h {
			t.Errorf("%s's head reads %+v (%v), want %+v", project, got, err, h)
		}
		rep := verify(t, w)
		if rep.First != nil || rep.Lines != n || rep.Head != h.Hash {
			t.Errorf("%s's rows check as %+v (first %+v), want %d whole lines to %s", project, rep, rep.First, n, h.Hash)
		}
		heads[project] = h
	}
	if heads["acme"].Hash == heads["tidy"].Hash {
		t.Errorf("acme and tidy have one head, %s", heads["acme"].Hash)
	}
}

// A line that is not the next link of its machine's chain, or whose hashes
// its payload and prev_hash do not make, is refused and leaves the head
// where it was.
//
// What it costs when this fails: a fleet's ledger takes a line out of its
// place, or one whose hash says it is something else.
func TestTheLedgerTakesOnlyTheNextLink(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	h := chain(t, w, "acme", 2)
	tampered := bytes.Replace(sealed(t, "acme", 3, "stop", h.Hash), []byte(`"action":"stop"`), []byte(`"action":"wake"`), 1)
	for name, line := range map[string][]byte{
		"a seq past the next":         sealed(t, "acme", 4, "stop", h.Hash),
		"a seq already taken":         sealed(t, "acme", 2, "stop", h.Hash),
		"a prev_hash not the head's":  sealed(t, "acme", 3, "stop", ledger.Genesis),
		"a payload its digest is not": tampered,
		"no JSON object":              []byte(`["stop"]`),
	} {
		if _, err := w.Append(t.Context(), line); !errors.Is(err, ErrRefusedLine) {
			t.Errorf("%s: %v, want the ledger's refusal", name, err)
		}
	}
	if got, err := w.Head(t.Context(), "box"); err != nil || got != h {
		t.Errorf("after the refusals the head is %+v (%v), want %+v", got, err, h)
	}
}

// A row changed after it was written, in a column or in its kept payload,
// is the row the chain check names.
//
// What it costs when this fails: a fleet's ledger is changed in its
// database and its check still passes.
func TestTheChainCheckNamesAChangedRow(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"its action":  `UPDATE ledger SET action = 'stop' WHERE seq = 2`,
		"its reason":  `UPDATE ledger SET reason = NULL WHERE seq = 2`,
		"its payload": `UPDATE content SET bytes = replace(bytes::VARCHAR, 'park', 'stop')::BLOB WHERE digest = (SELECT lower(hex(payload_digest)) FROM ledger WHERE seq = 2)`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, err := OpenWriter(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := w.Close(); err != nil {
					t.Error(err)
				}
			}()
			chain(t, w, "acme", 3)
			if _, err := w.s.db.ExecContext(t.Context(), change); err != nil {
				t.Fatal(err)
			}
			rep := verify(t, w)
			if rep.First == nil || rep.First.Seq != 2 || rep.First.Kind != ledger.DigestKind {
				t.Errorf("the check reads %+v, first %+v; want row 2 named by its digest", rep, rep.First)
			}
		})
	}
}

// With no machine named, the rows of every machine's chain come back, each
// machine's in seq order and one machine's after another's, so a reader
// checks each chain on its own.
//
// What it costs when this fails: a fleet's check reads one machine's chain
// and says nothing of another's, or reads two as one.
func TestEveryMachinesChainComesBackWhole(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	prev := map[string]string{"box": ledger.Genesis, "box-2": ledger.Genesis}
	for _, step := range []struct {
		machine string
		seq     int64
	}{{"box-2", 1}, {"box", 1}, {"box-2", 2}, {"box", 2}, {"box", 3}} {
		h, err := w.Append(t.Context(), sealedOn(t, step.machine, "acme", step.seq, "start", prev[step.machine]))
		if err != nil {
			t.Fatalf("%s's line %d: %v", step.machine, step.seq, err)
		}
		prev[step.machine] = h.Hash
	}
	var lines bytes.Buffer
	if err := w.LedgerLines(t.Context(), "", &lines); err != nil {
		t.Fatal(err)
	}
	var got []string
	for line := range bytes.SplitSeq(bytes.TrimSpace(lines.Bytes()), []byte("\n")) {
		var l ledger.Line
		if err := json.Unmarshal(line, &l); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %d", l.Machine, l.Seq))
	}
	if want := []string{"box 1", "box 2", "box 3", "box-2 1", "box-2 2"}; !slices.Equal(got, want) {
		t.Errorf("every machine's rows came back as %v, want %v", got, want)
	}
}
