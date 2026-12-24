package loop

// What a worker's rounds read of a down agent's folder, kept across them.
// While no session runs in it, an agent's folder changes only by hand, yet
// each round read it with git: a status a folder a round, most of what a
// fleet with every agent down cost its worker. A reading, one that could not
// read the folder too, is kept until the agent runs again or liveKeptFor has
// passed, so a change by hand is read within it. A round reads at most
// liveAnew folders anew, the longest unread first, so no state of a fleet, or
// of its git, has one round read them all.

import (
	"context"
	"time"
)

// liveKeptFor is how long a reading of a down agent's folder is kept.
const liveKeptFor = 5 * time.Minute

// liveAnew is how many folders a round reads anew: each is about seven git
// programs.
const liveAnew = 8

// LiveKept is, by folder, what was read of it: the agent's last run then,
// when it was read, and its live work, "" for none or for unread.
type LiveKept map[string]liveSeen

type liveSeen struct {
	ran, at time.Time
	why     string
}

// liveIn is the live work in dir, an agent's folder whose last run began at
// ran: kept where c keeps it and it is fresh, else read, while left, the
// reads this round may still make, is above 0. A folder whose turn has not
// come has what was last read of that run, else none. Only work read as
// there counts: an unread folder is no live work, though it holds a stop
// (R3, R5). A crew that keeps nothing reads every folder: with no record of
// what it read, a limit would leave the same ones unread each time.
func (c *Crew) liveIn(ctx context.Context, dir string, ran time.Time, left *int) string {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	s, ok := c.Lived[dir]
	ok = ok && s.ran.Equal(ran)
	if ok && now().Sub(s.at) < liveKeptFor {
		return s.why
	}
	if c.Lived != nil {
		if *left == 0 {
			return s.whyOf(ok)
		}
		*left--
	}
	why, st := c.Stand.Unsaved(ctx, dir, false)
	if !counted(st.Dirty) && !counted(st.Unpushed) {
		why = ""
	}
	if c.Lived != nil {
		c.Lived[dir] = liveSeen{ran: ran, at: now(), why: why}
	}
	return why
}

// whyOf is s's live work where s is of the run asked about.
func (s liveSeen) whyOf(same bool) string {
	if !same {
		return ""
	}
	return s.why
}
