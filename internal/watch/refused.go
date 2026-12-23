package watch

// A call a permission rule or the auto mode classifier refused, on which a
// turn then ended: its lead is told once, so the agent is not left at its
// prompt with work it could not do.

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Refused is a refused call's finding.
const Refused = "had a call refused"

// refusedFor is how long a refusal's rows stay open: past the day of events
// a round reads.
const refusedFor = 25 * time.Hour

// refusedFindings is a's finding where its session's last turn ended on a
// refused call and nothing has happened since, dated by the refusal, so the
// turns that end on the same one tell it once.
func refusedFindings(a Agent, events []spec.SpoolEvent) []Finding {
	if !a.State.Running() {
		return nil
	}
	mine := eventsOf(a, events)
	for _, e := range slices.Backward(mine) {
		switch e.Kind {
		case spec.SpoolToolBefore, spec.SpoolToolAfter, spec.SpoolToolFailed, spec.SpoolTurnStart:
			return nil
		case spec.SpoolTurnEnd:
			r, ok := refusalOf(e.Data["refused"])
			if !ok {
				return nil
			}
			lead := a.Parent
			if lead == formation.Operator {
				lead = ""
			}
			return []Finding{{Agent: a.Name, Kind: Refused, Since: r.At, Lead: lead, Detail: contract.RefusedWords(r)}}
		}
	}
	return nil
}

// refusalOf is a turn end's refused data as its row gives it, false where it
// has none or no time.
func refusalOf(v any) (spec.RefusedCall, bool) {
	var r spec.RefusedCall
	b, err := json.Marshal(v)
	ok := err == nil && json.Unmarshal(b, &r) == nil && !r.At.IsZero()
	return r, ok
}

// refusedKept is whether key is a refusal's told within refusedFor: its rows
// stay open while a later turn may end on the same one.
func refusedKept(key string, now time.Time) bool {
	return toldWithin(key, Refused, refusedFor, now)
}

// toldWithin is whether key is a kind's finding dated less than d before now.
func toldWithin(key, kind string, d time.Duration, now time.Time) bool {
	_, rest, ok := strings.Cut(key, "|")
	since, found := strings.CutPrefix(rest, kind+"|")
	if !ok || !found {
		return false
	}
	at, err := time.Parse(time.RFC3339, since)
	return err == nil && now.Sub(at) < d
}
