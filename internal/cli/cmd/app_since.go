package cmd

// What the app says happened in a fleet since a person last looked at it:
// skein's own failures and refusals from the ledger, and the sessions that
// ended from the hook events. The last look is a row the Engine keeps, and
// only the app moves it.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// looks is the app's reader of the last look, and what moves it: nothing in an
// agent's session, which is no person's look, or under --dry-run, which writes
// nothing (R1).
func (s *appSource) looks(agent string) tui.Looks {
	if agent != "" || ui.Run.DryRun {
		return tui.Looks{Since: s.since}
	}
	return tui.Looks{Since: s.since, Mark: func(ctx context.Context, fleet string, at time.Time) error {
		return engineKept(s.d.State).PutAppLook(ctx, fleet, at)
	}}
}

// since is what happened in fleet since the last look at it, or why that
// could not be read. Where no Engine has ever run nobody has looked, and none
// can keep a look: it is not read, so leaving the overview puts none.
func (s *appSource) since(ctx context.Context, fleet string) tui.Since {
	out := tui.Since{Fleet: fleet, Read: time.Now()}
	at, err := engineKept(s.d.State).AppLooked(ctx, fleet)
	switch {
	case errors.Is(err, spec.ErrEngineNeverRan):
		return tui.Since{Fleet: fleet}
	case err != nil:
		out.Why, out.NotOwned = err.Error(), errors.Is(err, spec.ErrEngineNotOwned)
		return out
	case at.IsZero():
		return out
	}
	out.Looked = at
	lines, bad, err := ledger.ReadPick(s.d, fleet, spec.LedgerPick{Since: at,
		Actions: []string{ledger.FailedAction, ledger.Refused, ledger.RefusedStop, spec.LedgerBlocked}})
	if err != nil {
		out.Why = err.Error()
		return out
	}
	if bad > 0 {
		out.Why = "some of the history's lines don't read"
		return out
	}
	ends, err := statusread.Events{State: s.d.State, List: Engine.List, Reads: EngineReads}.OfKind(fleet, spec.SpoolSessionEnd, at, out.Read) //nolint:contextcheck // the event port takes no context and bounds its own wait
	if err == nil && len(ends.Unread) > 0 {
		err = errors.New(strings.Join(ends.Unread, "; "))
	}
	if err != nil {
		out.Why = err.Error()
		return out
	}
	happened(&out, lines, ends.Events)
	return out
}

// startFailed is whether a failed line's reason is a start's: apply leads it
// with what it was doing.
func startFailed(reason string) bool {
	did, _, _ := strings.Cut(reason, ":")
	return did == plan.Start || did == plan.Resume || did == plan.Restart
}

// happened puts lines and ends in s: the newest line first, and each agent
// whose session ended once. A session that ended to be cleared or resumed is
// still its agent's, so that is no exit.
func happened(s *tui.Since, lines []ledger.Line, ends []spec.SpoolEvent) {
	for _, l := range slices.Backward(lines) {
		reason, _, _ := strings.Cut(l.Reason, "\n")
		h := tui.Happened{Agent: l.Agent, Reason: reason, At: l.At, Start: startFailed(reason)}
		if l.Action == ledger.FailedAction {
			s.Failed = append(s.Failed, h)
		} else {
			s.Refused = append(s.Refused, h)
		}
	}
	for _, e := range ends {
		if r := e.Str("reason"); e.Agent != "" && r != "clear" && r != "resume" && !slices.Contains(s.Exited, e.Agent) {
			s.Exited = append(s.Exited, e.Agent)
		}
	}
}
