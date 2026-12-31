//go:build cgo

package upkeep

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A sweep's lines go onto the chain while commands record their own: each
// takes its place as it is written, so none is refused for a head that moved.
//
// What it costs when this fails: a command run during a sweep leaves the
// ledger with no word of what the sweep deleted.
func TestASweepsLinesAreKeptBesideACommands(t *testing.T) {
	t.Parallel()
	const each = 40
	db, err := store.OpenFleetWriter(t.Context(), paths.Dirs{State: filepath.Join(isolate.TempDir(t), "state")}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	command, err := json.Marshal(ledger.Line{Machine: "box", At: at, Project: "acme", Agent: "hub", Action: ledger.Sent, Reason: "held"})
	if err != nil {
		t.Fatal(err)
	}
	k := &Keeper{Host: "box", Say: t.Errorf}
	var wg sync.WaitGroup
	wg.Go(func() {
		for range each {
			if err := db.RecordLine(t.Context(), "acme", command); err != nil {
				t.Errorf("a command's line: %v", err)
			}
		}
	})
	wg.Go(func() {
		swept := make([]spec.Swept, each)
		for i := range swept {
			swept[i] = spec.Swept{Table: "events", Deleted: 1, Cutoff: at}
		}
		k.ledgerSwept(t.Context(), "acme", db, swept, at, spec.SweepRule{KeepDays: 30, From: "the default"})
	})
	wg.Wait()
	var out bytes.Buffer
	if err := db.LedgerAfter(t.Context(), "box", 0, &out); err != nil {
		t.Fatal(err)
	}
	if report, err := ledger.Verify(bytes.NewReader(out.Bytes())); err != nil || report.First != nil || report.Lines != 2*each {
		t.Errorf("the chain after both: %+v, %v, want %d whole lines", report, err, 2*each)
	}
}
