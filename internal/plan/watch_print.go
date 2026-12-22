package plan

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
)

// Moves is a trigger that fires when the print latest hands back has moved:
// the roster's tree, with every file its load read and every folder it
// looked in, machine.toml and the instruction files among them. It reads by
// stat alone, each poll, against the print as it was seen (Print.Seen): a
// file written just before the round read it is not a move until it is
// written again. A print that moved fires once, "changed: <path>";
// the next fires only once a round hands back a print of its own, so a
// file that keeps moving starts one round each round, not one each poll. A
// nil print, or one with no paths, fires nothing.
func Moves(poll time.Duration, latest func() *fingerprint.Print) Trigger {
	return func(ctx context.Context, ch chan<- Event) {
		var told *fingerprint.Print
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(poll):
			}
			p := latest()
			if p == nil || p == told || len(p.Paths()) == 0 {
				continue
			}
			if path, moved := p.Seen().Moved(); moved {
				send(ctx, ch, Event{Why: "changed: " + path})
				told = p
			}
		}
	}
}
