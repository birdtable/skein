//go:build cgo

package store

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's writer keeps spec.QueueRows, over its own database.
//
// What it costs when this fails: a round that sends its queued start again
// leaves two rows of one start, or a start that ran stays waiting.
func TestTheWriterKeepsTheFleetsQueue(t *testing.T) {
	t.Parallel()
	contract.QueueRows(t, func(t *testing.T) spec.QueueRows {
		t.Helper()
		w, err := OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	})
}
