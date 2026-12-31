package lifecycle

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Runs is what the ledger gained in the last hour for a roster's project:
// the lines, the limit doctor warns above (the roster's
// runs_warn_per_hour, or the default), and the biggest kinds of line. It is
// read always, so a loop is a number before it is a warning.
type Runs struct {
	LastHour int                  `json:"lastHour"`
	Limit    int                  `json:"limit"`
	ByReason []ledger.GrowthEntry `json:"byReason"`
	// Unread is why the ledger could not be read, so nothing was counted.
	Unread string `json:"unread,omitempty"`
}

// RunsGrowth is Runs for project, its log under d, whose roster warns above limit, read at
// now, its kinds an empty list and never null. No project (a roster that does
// not load, which doctor's roster line says) gives the zero reading, and a log
// that cannot be read says why in Unread (R5). It writes nothing.
func RunsGrowth(d paths.Dirs, project string, limit int, now time.Time) Runs {
	out := Runs{Limit: limit, ByReason: []ledger.GrowthEntry{}}
	if project == "" {
		return out
	}
	lines, _, err := ledger.ReadPick(d, project, spec.LedgerPick{Since: now.Add(-time.Hour)})
	if err != nil {
		out.Unread = err.Error()
		return out
	}
	g := ledger.GrowthOf(lines, project, now, time.Hour, 3)
	out.LastHour = g.Lines
	if g.Reason != nil {
		out.ByReason = g.Reason
	}
	return out
}

// Warnings is doctor's warning when the last hour is above the limit: a
// loop writes ten lines a minute where a quiet watch writes one.
func (r Runs) Warnings() []string {
	if r.Unread != "" {
		return []string{"the history is unread, so its lines of the last hour are not counted: " + r.Unread}
	}
	if r.LastHour <= r.Limit {
		return nil
	}
	kinds := make([]string, len(r.ByReason))
	for i, e := range r.ByReason {
		kinds[i] = fmt.Sprintf("%d × %s: %s", e.N, e.Action, e.Reason)
		if len(e.Agents) > 0 {
			kinds[i] += " (" + strings.Join(e.Agents, ", ") + ")"
		}
	}
	return []string{fmt.Sprintf("the history grew by %d lines in the last hour; a quiet fleet writes about 60, and doctor warns above %d (runs_warn_per_hour in skein.toml): %s",
		r.LastHour, r.Limit, strings.Join(kinds, "; "))}
}
