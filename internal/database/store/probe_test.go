//go:build cgo

package store

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Test: a probe's state is read back as it was last put, in a fleet's
// database, which step 2 gives the table.
func TestAProbesStateIsReadBack(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenFleetWriter(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	want := spec.ProbeState{Name: "disk", LastRun: at.Add(time.Minute), FailingSince: at, Code: 2, Output: "disk full"}
	for _, s := range []spec.ProbeState{{Name: "disk", LastRun: at}, want} {
		if err := w.PutProbe(ctx, "acme", s); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.Probes(ctx, "acme")
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("read back %+v, %v; want %+v", got, err, want)
	}
}
