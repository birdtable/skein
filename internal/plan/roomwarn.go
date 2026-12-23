package plan

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
)

// RoomWarnings is check's warning for each idle_timeout = never that
// make-room reads past: it parks by park_after alone, which the agent leaves
// unset, so the agent is parked at its prompt all the same. A top
// agent is never parked for room, so it is not named. One warning per
// idle_timeout line, naming the agents it reaches.
func RoomWarnings(t *roster.Tree) []roster.Warning {
	var order []roster.Source
	who := map[roster.Source][]string{}
	for _, a := range t.Formation.Agents {
		if a.ReportsTo == "" || a.ReportsTo == formation.Operator {
			continue
		}
		e, err := t.Resolve(a.Name)
		if err != nil || e.IdleTimeout != formation.Never || e.ParkAfter != "" {
			continue
		}
		src := e.Sources["idle_timeout"][0]
		if who[src] == nil {
			order = append(order, src)
		}
		who[src] = append(who[src], a.Name)
	}
	out := make([]roster.Warning, 0, len(order))
	for _, src := range order {
		out = append(out, roster.Warning{File: src.File, Line: src.Line,
			Msg: fmt.Sprintf("idle_timeout = never does not stop pausing: a start short of room can pause %s once idle %s. Set park_after = \"never\" to prevent it",
				strings.Join(who[src], ", "), ParkFloor)})
	}
	return out
}
