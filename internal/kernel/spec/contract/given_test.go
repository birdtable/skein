package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
)

// The fake keeps the port, as the engine's store is held to in its own
// package.
//
// What it costs when this fails: a test over the fake passes where the
// store would keep other copies, and a guard reads what was never given.
func TestGivenCopiesContract(t *testing.T) {
	t.Parallel()
	t.Run("fake", func(t *testing.T) {
		t.Parallel()
		GivenCopies(t, func(*testing.T) spec.GivenCopies { return &fake.Given{} })
	})
}
