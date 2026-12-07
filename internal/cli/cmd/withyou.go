package cmd

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/talk"
)

// markWithYou sets each roster agent's WithYou from the operator's
// /skein:focus and /skein:unfocus in the spool, one read for the round
// A roster with [talk] window = "never" marks none.
func (fl *crew) markWithYou() {
	win, ok := fl.Roster.TalkWindow()
	if !ok {
		return
	}
	var all []string
	for _, a := range fl.Agents {
		all = append(all, a.Name)
	}
	states := talk.ReadAll(fl.Dirs, fl.Roster.Project, all, fleetNow(), win)
	for i := range fl.Agents {
		a := &fl.Agents[i]
		a.WithYou = states[a.Name].Reason()
		if a.WithYou == "" {
			fl.kick(a.Name)
			continue
		}
		if a.Held == 0 {
			continue
		}
		// notes sent under a focus do not wake an on-demand agent the operator is focused on
		if notes, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, a.Name); err == nil && talk.Withholds(fl.Dirs, fl.Roster.Project, a.Name, notes, fleetNow()) {
			a.Held = 0
		}
	}
}

// withYou is why name is with a person now, "" when it is not.
func (fl *crew) withYou(name string) string {
	for _, a := range fl.Agents {
		if a.Name == name {
			return a.WithYou
		}
	}
	return ""
}

// talkRefuses refuses an agent's park or stop of one the operator
// has focused on, and counts it. A person's own park or stop goes through,
// since it is theirs to make. verb is the ledger's what: ledger.WithYouPark
// or ledger.WithYouStop.
func (fl *crew) talkRefuses(verb string, targets ...string) int {
	by := os.Getenv("SKEIN_AGENT")
	if by == "" {
		return 0
	}
	for _, t := range targets {
		why := fl.withYou(t)
		if why == "" || t == by { // an agent's stand-down of itself is its own
			continue
		}
		if !con.DryRun() {
			_ = ledger.Append(fl.Dirs, ledger.WithYouLine(fleetNow(), fl.Roster.Project, t, verb, why, by)) //nolint:errcheck // the refusal is said below
		}
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s is %s: the operator focused on it, and a %s of it by %s waits until the focus ends. "+
			"It is theirs to %s sooner, or to end the focus with /skein:unfocus in its session",
			t, why, strings.TrimPrefix(verb, "refused "), by, strings.TrimPrefix(verb, "refused ")))))
	}
	return 0
}

// holdFor is whether a note from from to name waits for the operator: an
// agent's note to an agent they have focused on. A person's own note goes
// through, and so does an agent's note to itself. The window it returns is
// the roster's default focus length, which the note carries as its hold.
func (fl *crew) holdFor(name, from string) (talk.State, time.Duration) {
	win, ok := fl.Roster.TalkWindow()
	if !ok || from == formation.Operator || from == name {
		return talk.State{}, 0
	}
	s := talk.Read(fl.Dirs, fl.Roster.Project, name, fleetNow(), win)
	if s.Unread != "" { // a note that waits on unread turns waits for ever: it is posted as ever
		return talk.State{}, 0
	}
	return s, win
}

// heldWords tells the sender why its note waits, and that nothing is lost.
func heldWords(name string, s talk.State) string {
	return fmt.Sprintf("held: %s is %s, and the operator's focus is not cut by an agent's note. It is delivered when the focus ends, and nothing is dropped", name, s.Reason())
}

// kick delivers what a lapsed focus held back to an agent that runs: a
// line in its inbox makes its FileChanged hook fire, so nothing waits on a
// hook that may not come. A dry run writes nothing.
func (fl *crew) kick(name string) {
	if con.DryRun() {
		return
	}
	if notes, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, name); err == nil && slices.ContainsFunc(notes, func(n inbox.Note) bool { return n.Hold != "" }) {
		_ = inbox.Kick(fl.Dirs, fl.Roster.Project, name, fleetNow()) //nolint:errcheck // the next round writes it again
	}
}
