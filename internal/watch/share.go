package watch

// An agent whose gh call was refused for its share of the hour: its lead is
// told once a spell, since the agent may see an empty answer and no reason.

import (
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/hourshare"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ShareSpent is a refused agent's finding.
const ShareSpent = "is past its share of GitHub calls"

// shareFor is how long a spell's rows stay open: past the day of events a
// round reads.
const shareFor = 25 * time.Hour

// shareFinding is a's finding where a call of its was refused for its share
// in the last hour. A spell is the refusals less than an hour apart, and is
// dated by its first, so it is told once however long it lasts.
func shareFinding(a Agent, events []spec.SpoolEvent, now time.Time) []Finding {
	var since time.Time
	last := now
	for _, e := range slices.Backward(events) {
		if e.Kind != spec.SpoolGuardDecision || e.Agent != a.Name || e.Str("guard") != hourshare.Share {
			continue
		}
		if last.Sub(e.TS) >= hourshare.Window {
			break
		}
		since, last = e.TS, e.TS
	}
	if since.IsZero() {
		return nil
	}
	lead := a.Parent
	if lead == formation.Operator {
		lead = ""
	}
	return []Finding{{Agent: a.Name, Kind: ShareSpent, Since: since, Lead: lead, Operator: lead == "",
		Detail: "its gh calls that ask GitHub something are refused until the hour moves on; skein fleet show says when"}}
}

// shareKept is whether key is a spell told within shareFor: its rows stay
// open through a round that did not read it.
func shareKept(key string, now time.Time) bool {
	return toldWithin(key, ShareSpent, shareFor, now)
}
