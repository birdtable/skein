package cmd

// A start, or any command whose apply the Engine's worker does, says each
// action that took as it lands, not all at the end.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// landing is a door whose answers, not done yet and done, say at once each
// action of its Command that took and was not said yet, and leave those out
// of the done answer, so the closing words say none of them again. Each
// action, taken or not, is told for --json then too (toldActions), in order.
type landing struct {
	spec.EngineDoor
	id    string
	said  int
	lines *startLines // a fleet start's own lines, nil for any other command
}

// sayingLanded is d, saying its Commands' actions as they land, a fleet
// start's by lines: nil where d is.
func sayingLanded(d spec.EngineDoor, lines *startLines) spec.EngineDoor {
	if d == nil {
		return nil
	}
	return &landing{EngineDoor: d, lines: lines}
}

// Applied is the door's Applied, each new action that took said.
func (l *landing) Applied(ctx context.Context, id string, wait time.Duration) (spec.EngineApplied, bool, error) {
	a, done, err := l.EngineDoor.Applied(ctx, id, wait)
	if err != nil || a.Declined != "" {
		return a, done, err
	}
	if id != l.id {
		l.id, l.said = id, 0
	}
	for ; l.said < len(a.Actions); l.said++ {
		x := a.Actions[l.said]
		toldActions([]spec.EngineAction{x})
		if l.lines != nil && l.lines.landed(x) {
			continue
		}
		if saidAsLanded(x) {
			con.Info("%s", con.Note(actionLine(x)))
		}
	}
	if done {
		a.Actions = slices.DeleteFunc(slices.Clone(a.Actions), func(x spec.EngineAction) bool {
			return saidAsLanded(x) || l.lines != nil && l.lines.says(x)
		})
	}
	return a, done, err
}

// saidAsLanded is whether x is said as it lands: an action that took. A
// refusal, a queue and the closing words wait for the end, where the
// closing words count them.
func saidAsLanded(x spec.EngineAction) bool {
	return x.Outcome == spec.EngineActionDone && !strings.HasPrefix(x.Action, closingMark)
}

// actionLine is x as a line: its action, and its reason where it has one.
func actionLine(x spec.EngineAction) string {
	if x.Reason == "" {
		return x.Action
	}
	return x.Action + ": " + x.Reason
}
