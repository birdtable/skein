//go:build cgo

package store

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's database keeps the two contracts the files and the fake keep, so
// what is read from it is what the callers were written against.
func TestAFleetsDatabaseKeepsTheSendAndWaitContracts(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T) *Writer {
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
	t.Run("sends", func(t *testing.T) {
		t.Parallel()
		contract.SendLog(t, func(t *testing.T) spec.SendLog {
			t.Helper()
			return open(t)
		})
	})
	t.Run("waits", func(t *testing.T) {
		t.Parallel()
		contract.WaitRecord(t, func(t *testing.T) spec.WaitRecord {
			t.Helper()
			return open(t)
		})
	})
}
