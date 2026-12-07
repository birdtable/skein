package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
)

// The fake keeps the queue's port, as the engine's store and its client
// are held to in their own packages.
//
// What it costs when this fails: a test of the Orchestrator's round over
// the fake passes where the store would keep two rows of one start.
func TestQueueRowsContract(t *testing.T) {
	t.Parallel()
	QueueRows(t, func(*testing.T) spec.QueueRows { return &fake.Queue{} })
}
