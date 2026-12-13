package loop

// What a worker's rounds read of a down agent's folder, kept across them.
// While no session runs in it, an agent's folder changes only by hand, yet
// each round read it with git: a status a folder a round, most of what a
// fleet with every agent down cost its worker. A reading is kept until the
// agent runs again or liveKeptFor has passed, so a change by hand is read
// within it; a folder that could not be read is read again the next round.

import (
	"context"
	"time"
)

// liveKeptFor is how long a reading of a down agent's folder is kept.
const liveKeptFor = 5 * time.Minute

// LiveKept is, by folder, what was read of it: the agent's last run then,
// when it was read, and its live work, "" for none.
type LiveKept map[string]liveSeen

type liveSeen struct {
	ran, at time.Time
	why     string
}

// liveIn is the live work in dir, an agent's folder whose last run began at
// ran: kept where c keeps it and it is fresh, else read. Only work read as
// there counts: an unread folder is no live work, though it holds a stop
// (R3, R5).
func (c *Crew) liveIn(ctx context.Context, dir string, ran time.Time) string {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	if s, ok := c.Lived[dir]; ok && s.ran.Equal(ran) && now().Sub(s.at) < liveKeptFor {
		return s.why
	}
	why, st := c.Stand.Unsaved(ctx, dir, false)
	if !counted(st.Dirty) && !counted(st.Unpushed) {
		why = ""
	}
	if c.Lived != nil && (st.Dirty != nil || st.Unpushed != nil) {
		c.Lived[dir] = liveSeen{ran: ran, at: now(), why: why}
	}
	return why
}
