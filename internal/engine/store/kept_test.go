//go:build cgo

package store

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The machine's database keeps the sends' and the room's contracts and a
// fleet's the waits', the ones the files and the fake keep, so what is read
// from them is what the callers were written against.
func TestTheDatabasesKeepTheSendRoomAndWaitContracts(t *testing.T) {
	t.Parallel()
	closed := func(t *testing.T, w *Writer, err error) *Writer {
		t.Helper()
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
			w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
			return closed(t, w, err)
		})
	})
	t.Run("room", func(t *testing.T) {
		t.Parallel()
		contract.MachineRoom(t, func(t *testing.T) spec.MachineRoom {
			t.Helper()
			w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
			return closed(t, w, err)
		})
	})
	t.Run("job runs", func(t *testing.T) {
		t.Parallel()
		contract.JobHistory(t, func(t *testing.T) spec.JobHistory {
			t.Helper()
			w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
			return closed(t, w, err)
		})
	})
	t.Run("runs", func(t *testing.T) {
		t.Parallel()
		contract.EngineRuns(t, func(t *testing.T) spec.EngineRuns {
			t.Helper()
			w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
			return closed(t, w, err)
		})
	})
	t.Run("waits", func(t *testing.T) {
		t.Parallel()
		contract.WaitRecord(t, func(t *testing.T) spec.WaitRecord {
			t.Helper()
			w, err := OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
			return closed(t, w, err)
		})
	})
}
