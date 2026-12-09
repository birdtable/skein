package cmd

import (
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
)

var memoryHoldRows sync.Map //nolint:gochecknoglobals // the tests' stand-in for each Engine's fleet databases

// memoryHolds are the holds of the Engine of state, as wire_engineclient.go
// hands in the door's.
func memoryHolds(state string) spec.HoldRows {
	v, _ := memoryHoldRows.LoadOrStore(state, &holdfake.Holds{})
	return v.(*holdfake.Holds)
}
