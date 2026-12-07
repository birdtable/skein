package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
)

// The suite every FactRows is held to, run against the fake.
func TestTheFakeKeepsTheFactRowsContract(t *testing.T) {
	t.Parallel()
	FactRows(t, func(*testing.T) spec.FactRows { return &fake.FactRows{} })
}
