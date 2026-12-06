package doctor

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// A blocking access finding ends not ready (#3468, G-603): the contract a
// script branches on.
//
// What it costs when this fails: a script reads a signed-out home as done,
// or as a run that tried and failed.
func TestABlockingFindingEndsNotReady(t *testing.T) {
	t.Parallel()
	if got := ending.KindOf(Blocked()); got != ending.NotReady {
		t.Errorf("a blocking finding ends %q, want %q", got, ending.NotReady)
	}
}
