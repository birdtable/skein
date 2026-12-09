//go:build cgo

package store

import (
	"path/filepath"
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
	t.Run("runs", func(t *testing.T) {
		t.Parallel()
		contract.EngineRuns(t, func(t *testing.T) spec.EngineRuns {
			t.Helper()
			w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
			return closed(t, w, err)
		})
	})
	t.Run("sizes", func(t *testing.T) {
		t.Parallel()
		contract.DatabaseSizes(t, func(t *testing.T) spec.DatabaseSizes {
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

// FileSize counts a database's write-ahead log with its file, and a
// database that is not there is an error, not 0 bytes.
//
// What it costs when this fails: a database's growth reads low while its
// writes wait in the log, or a missing file reads as an empty database.
func TestFileSizeCountsTheWriteAheadLog(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	w, err := OpenMachineWriter(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := d.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	n, err := FileSize(p)
	if err != nil || n <= 0 {
		t.Fatalf("the machine's database: %d bytes, %v", n, err)
	}
	if _, err := FileSize(filepath.Join(d.State, "none.duckdb")); err == nil {
		t.Fatal("a database that is not there was read")
	}
}
