package plan

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
)

// RoomWarnings is check's warning for each idle_timeout = never that
// make-room reads past: it parks by park_after alone, which the agent leaves
// unset, so the agent is parked at its prompt all the same (#2503). A top
// agent is never parked for room, so it is not named. One warning per
// idle_timeout line, naming the agents it reaches.
func RoomWarnings(t *config.Tree) []config.Warning {
	var order []config.Source
	who := map[config.Source][]string{}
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
	out := make([]config.Warning, 0, len(order))
	for _, src := range order {
		out = append(out, config.Warning{File: src.File, Line: src.Line,
			Msg: fmt.Sprintf("idle_timeout = never does not keep %s from being parked for room: park_after is unset, so a start that waits parks it once idle %s, whatever it was told, or past %s at the latest. Set park_after = \"never\" to keep it up",
				strings.Join(who[src], ", "), ParkFloor, DefaultParkAfter)})
	}
	return out
}
