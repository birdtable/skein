package loop

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/talk"
)

// MarkWithYou sets each roster agent's WithYou from the operator's
// /skein:focus and /skein:unfocus in the spool, one read for the round
// A roster with [talk] window = "never" marks none.
func (c *Crew) MarkWithYou() {
	win, ok := c.Roster.TalkWindow()
	if !ok {
		return
	}
	var all []string
	for _, a := range c.Agents {
		all = append(all, a.Name)
	}
	states := talk.ReadAll(c.Dirs, c.Roster.Project, all, c.Now(), win)
	for i := range c.Agents {
		a := &c.Agents[i]
		a.WithYou = states[a.Name].Reason()
		if a.WithYou == "" {
			c.kick(a.Name)
			continue
		}
		if a.Held == 0 {
			continue
		}
		// notes sent under a focus do not wake an on-demand agent the operator is focused on
		if notes, _, err := inbox.Held(c.Dirs, c.Roster.Project, a.Name); err == nil && talk.Withholds(c.Dirs, c.Roster.Project, a.Name, notes, c.Now()) {
			a.Held = 0
		}
	}
}

// kick delivers what a lapsed focus held back to an agent that runs: a
// line in its inbox makes its FileChanged hook fire, so nothing waits on a
// hook that may not come. A dry run writes nothing.
func (c *Crew) kick(name string) {
	if c.Dry() {
		return
	}
	if notes, _, err := inbox.Held(c.Dirs, c.Roster.Project, name); err == nil && slices.ContainsFunc(notes, func(n inbox.Note) bool { return n.Hold != "" }) {
		_ = inbox.Kick(c.Dirs, c.Roster.Project, name, c.Now()) //nolint:errcheck // the next round writes it again
	}
}

// Wake is the notes held for agent, as its first prompt: its FileChanged
// hook fires only for a note written after the session started.
// They are marked taken once its launch is recorded, and mark is the
// inbox line they run to, which its bind delivers only what came after.
func (c *Crew) Wake(project, agent string) (wake string, mark int) {
	notes, mark, err := inbox.Held(c.Dirs, project, agent)
	if err != nil || len(notes) == 0 || talk.Withholds(c.Dirs, project, agent, notes, c.Now()) {
		return "", 0
	}
	for _, n := range notes {
		if n.Hold != "" && !c.Dry() {
			_ = ledger.Append(c.Dirs, ledger.ReleasedLine(c.Now(), project, agent, n.ID, c.Now().Sub(n.At))) //nolint:errcheck // the note is delivered either way
		}
	}
	if c.Taken == nil {
		c.Taken = map[string]int{}
	}
	c.Taken[agent] = mark
	return strings.TrimSpace(inbox.Wake(notes)), mark
}
