package main

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// The binary's ledger refuses a line whose kind is neither skein's nor
// namespaced, and writes nothing for it, and takes every one of skein's own
// kinds and a namespaced one.
//
// What it costs when this fails: a misspelt action lands in runs.jsonl, and
// what reads the ledger counts a kind nothing else writes.
func TestTheBinaryChecksLedgerKinds(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	if err := ledger.Append(d, ledger.Line{Project: "acme", Action: "reconciled", Reason: "an unknown kind"}); !errors.Is(err, ledger.ErrKind) {
		t.Errorf("a bare unknown kind: %v, want ErrKind", err)
	}
	want := 0
	for _, k := range append(words.LedgerKinds, words.LedgerKind{Kind: "acme.reconciled"}) {
		if err := ledger.Append(d, ledger.Line{Project: "acme", Action: k.Kind, Reason: "a known kind"}); err != nil {
			t.Errorf("%q: %v", k.Kind, err)
			continue
		}
		want++
	}
	lines, bad, err := ledger.Read(d, "acme")
	if err != nil || bad != 0 {
		t.Fatalf("reading the ledger back: %d bad, %v", bad, err)
	}
	if len(lines) != want {
		t.Errorf("the ledger holds %d lines, want %d: the unknown kind was written", len(lines), want)
	}
	for _, l := range lines {
		if l.Action == "reconciled" {
			t.Errorf("the unknown kind was written: %+v", l)
		}
	}
}
