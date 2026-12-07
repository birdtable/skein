package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The binary's ledger refuses a line whose kind is neither skein's nor
// namespaced before it is sent, and sends every one of skein's own kinds and
// a namespaced one.
//
// What it costs when this fails: a misspelt action lands in the ledger, and
// what reads it counts a kind nothing else writes.
func TestTheBinaryChecksLedgerKinds(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if err := ledger.Append(d, ledger.Line{Project: "acme", Action: "reconciled", Reason: "an unknown kind"}); !errors.Is(err, ledger.ErrKind) {
		t.Errorf("a bare unknown kind: %v, want ErrKind", err)
	}
	// no skein-engine runs here, so a line that passes the check ends there
	for _, k := range append(words.LedgerKinds, words.LedgerKind{Kind: "acme.reconciled"}) {
		if err := ledger.Append(d, ledger.Line{Project: "acme", Action: k.Kind, Reason: "a known kind"}); !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%q: %v, want it sent to skein-engine", k.Kind, err)
		}
	}
}

// The binary's ledger is skein-engine's: with none up a read is an error,
// and a runs.jsonl in the state folder is neither read nor written.
//
// What it costs when this fails: an old file answers for the ledger, or a
// command goes on as if nothing had happened when the ledger is unread.
func TestTheBinaryKeepsNoLedgerFile(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	old := filepath.Join(d.State, "runs.jsonl") // the file an older skein kept
	was := []byte(`{"schema":1,"project":"acme","action":"sent","at":"2026-01-02T03:04:05Z"}` + "\n")
	if err := os.WriteFile(old, was, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _, err := ledger.Read(d, "acme"); !errors.Is(err, spec.ErrEngineDown) || len(got) != 0 {
		t.Errorf("a read with no skein-engine: %d lines, %v, want none and ErrEngineDown", len(got), err)
	}
	if err := ledger.Append(d, ledger.Line{Project: "acme", Action: ledger.Sent}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a line with no skein-engine: %v, want ErrEngineDown", err)
	}
	if now, err := os.ReadFile(old); err != nil || string(now) != string(was) {
		t.Errorf("runs.jsonl now holds %q (%v), want it left as it was", now, err)
	}
}
