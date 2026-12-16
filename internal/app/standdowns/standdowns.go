// Package standdowns is a stand-down's request and its marks as a command
// reaches them: asked by stop, read by the fleet's round and status,
// cleared by a start or a park. The files are facts/marks'; a command is a
// surface and opens no store, so it comes here.
package standdowns

import (
	"time"

	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A Request is one stand-down asked of one session.
type Request = marks.Request

// Ask writes a request for session, or keeps the one already there for the
// same session (marks.Ask).
func Ask(d paths.Dirs, project, agent, session, by string, now time.Time) (Request, error) {
	return marks.Ask(d, project, agent, session, by, now)
}

// Read is the agent's request: marks.ErrNone without one.
func Read(d paths.Dirs, project, agent string) (Request, error) {
	return marks.Read(d, project, agent)
}

// Delivered is whether the wake or the block told the session of r.
func Delivered(d paths.Dirs, project, agent string, r Request) bool {
	return marks.Delivered(d, project, agent, r)
}

// Refused marks r as a request a stop refused to close over unsaved work.
func Refused(d paths.Dirs, project, agent string, r Request) error {
	return marks.Refused(d, project, agent, r)
}

// RefusedAt is when a stop refused to close r, zero when none did.
func RefusedAt(d paths.Dirs, project, agent string, r Request) time.Time {
	return marks.RefusedAt(d, project, agent, r)
}

// Clear takes the request and its marks away, after a close.
func Clear(d paths.Dirs, project, agent string) error {
	return marks.Clear(d, project, agent)
}
