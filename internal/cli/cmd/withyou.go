package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/talk"
)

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
// since it is theirs to make, and one skein can't tell the caller of does
// not. verb is the ledger's what: ledger.WithYouPark
// or ledger.WithYouStop.
func (fl *crew) talkRefuses(ctx context.Context, verb string, targets ...string) int {
	_, by, err := asker(ctx)
	if err != nil {
		return ending.As(ending.Refused, closed(ctx, ui.Refused(err.Error())))
	}
	if by == "" {
		return 0
	}
	for _, t := range targets {
		why := fl.withYou(t)
		if why == "" || t == by { // an agent's stand-down of itself is its own
			continue
		}
		if !con.DryRun() {
			_ = ledger.AppendContext(ctx, fl.Dirs, ledger.WithYouLine(fleetNow(), fl.Roster.Project, t, verb, why, by)) //nolint:errcheck // the refusal is said below
		}
		return ending.As(ending.Refused, closed(ctx, ui.Refused(fmt.Sprintf("%s is %s: the operator focused on it, and a %s of it by %s waits until the focus ends. "+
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
	if !ok || from == roster.Operator || from == name {
		return talk.State{}, 0
	}
	now := fleetNow()
	s := mailbox{fl.Dirs, &fl.focus}.taken(fl.Roster.Project, now).Of(name, now, win)
	if s.Unread != "" { // a note that waits on unread turns waits for ever: it is posted as ever
		return talk.State{}, 0
	}
	return s, win
}

// heldWords tells the sender why its note waits, and that nothing is lost.
func heldWords(name string, s talk.State) string {
	return fmt.Sprintf("held: %s is %s, and the operator's focus is not cut by an agent's note. It is delivered when the focus ends, and nothing is dropped", name, s.Reason())
}
