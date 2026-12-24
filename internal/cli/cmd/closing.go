package cmd

// An apply the Engine's worker did ends in the caller's terminal on the
// words the command's own apply ends on.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// closingMark starts the action a worker's apply sends its closing words as.
const closingMark = "ends "

// closed ends an apply on e, which the worker also tells its caller
// (closingReason).
func closed(ctx context.Context, e ui.Ending) int {
	tellEnding(ctx, e)
	return ui.End(e)
}

// died is ui.Die, whose words a worker also tells its caller, as closed's are.
func died(ctx context.Context, format string, a ...any) int {
	tellEnding(ctx, ui.Failed(fmt.Sprintf(format, a...)))
	return ui.Die(format, a...)
}

// tellEnding tells a worker's caller that its command ended on e, where the
// worker's own line says it another way; nothing in the command's own process.
func tellEnding(ctx context.Context, e ui.Ending) {
	tell(ctx, spec.EngineActionDone, closingMark+e.Word(), closingReason(e))
}

// applied says what the worker did, tells it for --json, and ends on its
// code (endedAs).
func applied(a spec.EngineApplied) int {
	toldActions(a.Actions)
	return endedAs(a)
}

// endedAs says what is left to say of what the worker did and ends on its
// code, with the closing words of its apply where it sent them.
func endedAs(a spec.EngineApplied) int { return (*startLines)(nil).endedAs(a) }

// endedAs is endedAs for a fleet start said by s, whose last line is its
// count; a nil s ends as any command does.
func (s *startLines) endedAs(a spec.EngineApplied) int {
	last := ""
	var words *ui.Ending
	worded := slices.ContainsFunc(a.Actions, func(x spec.EngineAction) bool { return strings.HasPrefix(x.Action, closingMark) })
	for _, x := range a.Actions {
		if word, ok := strings.CutPrefix(x.Action, closingMark); ok {
			e := closingWords(word, x.Reason)
			words = &e
			continue
		}
		line := actionLine(x)
		if x.Outcome == spec.EngineActionDone {
			con.Info("%s", con.Note(line))
			continue
		}
		last = line
		if !worded || !enginecmd.Queue(x) { // the closing words count a queue, as the command's own do
			ui.Warn("%s", line)
		}
	}
	if words != nil && s != nil {
		s.end(*words)
		if a.Code == 0 {
			return 0
		}
		return ending.As(ending.KindOf(a.Code), a.Code)
	}
	if words != nil {
		if !words.Short() {
			con.Info("%s", con.Note("the Engine applied it"))
		}
		if a.Code == 0 {
			return ui.End(*words)
		}
		return ending.As(ending.KindOf(a.Code), ui.End(*words))
	}
	if a.Code == 0 {
		return ui.End(ui.Done("the Engine applied it"))
	}
	if len(a.Replan) > 0 {
		return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(a.Replan[0]).Because(reasons.CauseFleetMoved)))
	}
	if last == "" {
		last = fmt.Sprintf("the Engine's run of it ended on %d", a.Code)
	}
	return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(last)))
}
