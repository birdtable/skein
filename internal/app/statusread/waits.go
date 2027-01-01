package statusread

import (
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
)

// Unsent is who had an event waiting under the state folder for a row, as
// listed once. The zero value lists nothing and vouches for nobody.
type Unsent struct {
	agents   map[string]time.Time
	sessions map[string]bool
	listed   bool
}

// ReadUnsent lists project's events with no row, as of now. A list that
// can't be read vouches for nobody (R5).
func ReadUnsent(state, project string, now time.Time) Unsent {
	agents, err := unsent.Agents(state, project, now)
	if err != nil {
		return Unsent{}
	}
	sessions, err := unsent.Sessions(state, project)
	return Unsent{agents: agents, sessions: sessions, listed: err == nil}
}

// None is whether no event of agent or of session was waiting.
func (u Unsent) None(agent, session string) bool {
	_, waits := u.agents[agent]
	return u.listed && !waits && !u.sessions[session]
}
