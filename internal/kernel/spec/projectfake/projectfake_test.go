package projectfake_test

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
)

// The fake registry of projects keeps the contract the store keeps, so a
// test that wires it meets what the machine's database would answer.
//
// What it costs when this fails: a test of a command that reads the
// registry passes on a behaviour the real one does not have.
func TestTheFakeKeepsTheProjectsContract(t *testing.T) {
	t.Parallel()
	contract.Projects(t, func(*testing.T) spec.ProjectRows { return &projectfake.Projects{} })
}
