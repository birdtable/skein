//go:build cgo

package store

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's writer keeps spec.GivenCopies, over its own database.
//
// What it costs when this fails: a guard reads a configuration, a lease or
// an approval that was replaced, or none where one was given.
func TestTheWriterKeepsWhatAHostWasGiven(t *testing.T) {
	t.Parallel()
	contract.GivenCopies(t, func(t *testing.T) spec.GivenCopies {
		t.Helper()
		w, err := OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	})
}
