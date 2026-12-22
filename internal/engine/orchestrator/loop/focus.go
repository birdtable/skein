package loop

import (
	"context"
	"slices"
	"strings"
	"time"
)

// A Focus is why the operator is with an agent, "" where not, and when that
// lapses, zero where it is not known.
type Focus struct {
	Why   string
	Until time.Time
}

// MarkWithYou sets each roster agent's WithYou from the operator's
// /skein:focus and /skein:unfocus in the spool, one read for the round
// A roster with [talk] window = "never" marks none.
func (c *Crew) MarkWithYou(ctx context.Context) {
	win, ok := c.Roster.TalkWindow()
	if !ok {
		return
	}
	var all []string
	for _, a := range c.Agents {
		all = append(all, a.Name)
	}
	with := c.Mail.Focus(c.Roster.Project, all, c.Now(), win)
	for i := range c.Agents {
		a := &c.Agents[i]
		a.WithYou, a.WithYouUntil = with[a.Name].Why, with[a.Name].Until
		if a.WithYou == "" {
			if c.SweepOnly == "" { // a send nudges its own agent, and the others are the Engine's worker's to kick
				c.kick(ctx, a.Name)
			}
			continue
		}
		if a.Held == 0 {
			continue
		}
		// notes sent under a focus do not wake an on-demand agent the operator is focused on
		if held, err := c.Mail.Held(c.Roster.Project, a.Name); err == nil && held.Withheld(c.Now()) {
			a.Held = 0
		}
	}
}

// kick delivers what a lapsed focus held back to an agent that runs: a
// line in its inbox makes its FileChanged hook fire, so nothing waits on a
// hook that may not come. Only the Engine's worker's rounds kick, so a
// command's read asks no agent's notes for it; the next round kicks.
// A dry run writes nothing.
func (c *Crew) kick(ctx context.Context, name string) {
	if c.Dry() || !c.Watching {
		return
	}
	if held, err := c.Mail.Held(c.Roster.Project, name); err == nil && slices.ContainsFunc(held.Notes, func(n Note) bool { return n.Focused }) {
		_ = c.Mail.Kick(ctx, c.Roster.Project, name, c.Now()) //nolint:errcheck // the next round writes it again
	}
}

// Wake is the notes held for agent, as its first prompt: its FileChanged
// hook fires only for a note written after the session started.
// They are marked taken once its launch is recorded, and mark is the
// inbox line they run to, which its bind delivers only what came after.
func (c *Crew) Wake(ctx context.Context, project, agent string) (wake string, mark int) {
	held, err := c.Mail.Held(project, agent)
	if err != nil || len(held.Notes) == 0 || held.Withheld(c.Now()) {
		return "", 0
	}
	for _, n := range held.Notes {
		if n.Focused && !c.Dry() {
			c.Mail.Released(ctx, project, agent, n.ID, c.Now().Sub(n.At), c.Now())
		}
	}
	if c.Taken == nil {
		c.Taken = map[string]int{}
	}
	c.Taken[agent] = held.Mark
	return strings.TrimSpace(held.Prompt()), held.Mark
}
