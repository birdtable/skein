package statusread

import (
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
)

// NoEventWaits is whether no event of agent or of session, as of now, waits
// under state for a row. A list that can't be read is not that (R5).
func NoEventWaits(state, project, agent, session string, now time.Time) bool {
	agents, err := unsent.Agents(state, project, now)
	if _, waits := agents[agent]; err != nil || waits {
		return false
	}
	sessions, err := unsent.Sessions(state, project)
	return err == nil && !sessions[session]
}
