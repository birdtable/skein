package cmd

import (
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/launchfake"
)

var memoryLaunchRows sync.Map //nolint:gochecknoglobals // the tests' stand-in for each Engine's fleet databases

// memoryLaunches are the launches of the Engine of state, as
// wire_engineclient.go hands in the door's.
func memoryLaunches(state string) spec.LaunchRows {
	v, _ := memoryLaunchRows.LoadOrStore(state, &launchfake.Launches{})
	return v.(*launchfake.Launches)
}
