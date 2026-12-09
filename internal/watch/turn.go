package watch

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The kinds of a failed turn's finding.
const (
	// TurnContinue is a turn the runtime ended on an API error that is not
	// the account's limit: after Thresholds.RetryGap skein posts the agent
	// itself one continue, once for each failed turn.
	TurnContinue = "continued after a failed turn"
	// TurnFailed is a run of failed turns past Thresholds.Retries: its lead
	// is told once for the run, and skein continues it no more.
	TurnFailed = "turn failed"
)

// Limited is an agent whose last turn the account's usage limit ended: it
// waits for the reset, so no stall, silence or failed turn is told of it.
func Limited(a Agent) bool { return strings.HasPrefix(a.Note, contract.LimitPrefix) }

// turnFindings is a's finding for the failed turns its session's events
// end on: none while its last turn ended well, began again, or ended on
// the limit; a continue for each failed turn, posted to the agent once its
// gap has passed, while the run of them is within Retries; and past it,
// one to its lead, dated from the run's first. The run is counted from the
// events, so a restarted Engine does not count it again, and a continue
// already posted is in the notice rows, so it is not posted twice.
func turnFindings(a Agent, mine []spec.SpoolEvent, now time.Time, th Thresholds, lead string) []Finding {
	var run []spec.SpoolEvent
	for _, e := range mine {
		switch e.Kind {
		case spec.SpoolTurnError:
			if e.Str("why") == contract.TurnLimit {
				run = nil
				continue
			}
			run = append(run, e)
		case spec.SpoolTurnEnd, spec.SpoolSessionStart:
			run = nil
		}
	}
	if len(run) == 0 || Limited(a) {
		return nil
	}
	last := run[len(run)-1]
	for _, e := range mine {
		if e.TS.After(last.TS) && e.Kind == spec.SpoolTurnStart {
			return nil // continued: the turn it began has not ended yet
		}
	}
	why := orNote(last.Str("why"), "an API error")
	if len(run) > th.Retries {
		return []Finding{{Agent: a.Name, Kind: TurnFailed, Since: run[0].TS, Lead: lead, Operator: lead == "",
			Detail: fmt.Sprintf("%d turns in a row ended on %s, the last at %s; skein continued %d and continues no more", len(run), why, last.TS.UTC().Format("15:04Z"), th.Retries)}}
	}
	if now.Sub(last.TS) < th.RetryGap {
		return nil
	}
	return []Finding{{Agent: a.Name, Kind: TurnContinue, Since: last.TS, Senders: []string{a.Name},
		Detail: fmt.Sprintf("continue: your last turn ended on %s at %s, an error of the API and not yours; this is skein's continue %d of %d, so carry on where you left off",
			why, last.TS.UTC().Format("15:04Z"), len(run), th.Retries)}}
}
