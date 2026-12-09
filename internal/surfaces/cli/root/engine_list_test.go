package root

// The Engine's list, as cmd/skein's wire_engineclient.go hands it in: through the
// door a test wires, and unread where it wires none.

import (
	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // the Engine's list, through the door the tests wire
	cmd.Engine = spec.Engine{List: func(state string) spec.FleetList {
		if cmd.EngineDoor == nil {
			return appengine.DoorList(nil)
		}
		return appengine.DoorList(cmd.EngineDoor(state))
	}}
}
