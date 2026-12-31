package observe

// What an agent's pane says of its state, for each surface that shows one:
// status, the fleet's round and the app.

import (
	"errors"
	"fmt"
	"strings"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// NeedsPane is whether d, the state of an agent whose unclosed run began at
// started (zero for none), is one only its pane can say: at Claude's trust
// dialog, or read as stopped. Claude writes no record before its first
// session, so with none only the pane says whether the process runs (R5).
func NeedsPane(d contract.Derived, started time.Time) bool {
	return !started.IsZero() && (d.State == contract.StoppedUnexpectedly || atTrust(d))
}

func atTrust(d contract.Derived) bool {
	return d.State == contract.WaitingOnYou && strings.HasPrefix(d.Note, contract.NeedTrust)
}

// ByPane is d as its agent's stored pane leaves it, and d itself where no
// pane is needed: row is asked only where one is.
func ByPane(d contract.Derived, started time.Time, row func() observed.PaneRow) contract.Derived {
	if !NeedsPane(d, started) {
		return d
	}
	r := row()
	return PaneSays(d, PaneOfRow(r, started), r.Now.Sub(started) < r.Grace)
}

// PaneOfRow is the pane r holds of the run begun at started. One no round has
// read in this run is held within the grace, and past it unread, as is one
// whose row could not be read, or that was running when the last round is
// unread.
func PaneOfRow(r observed.PaneRow, started time.Time) Pane {
	if r.Unread != nil {
		return Pane{Err: fmt.Errorf("%w: %w", ErrPaneRow, r.Unread)}
	}
	p := StoredPane(r.Pane, started, r.Last, r.Now)
	if errors.Is(p.Err, ErrNoRound) && r.Now.Sub(started) < r.Grace {
		return Pane{Hold: spec.Holding{Is: spec.HoldHeld}}
	}
	held := r.Pane.Of(started) && r.Pane.Pane == spec.PaneHeld
	if held && r.LastUnread != nil {
		return Pane{Err: fmt.Errorf("%w: the last round: %w", ErrPaneRow, r.LastUnread)}
	}
	return p
}

// PaneSays is d as p, the pane of its agent, leaves it. One that ended at the
// trust dialog stopped before it had a conversation, said with the folder to
// trust, as the plan's restart says it (#130). One whose pane runs was never
// stopped: young, within the grace of its start, it is starting, and later it
// is at a dialog Claude shows before a session, which only a person answers.
func PaneSays(d contract.Derived, p Pane, young bool) contract.Derived {
	trust, exit := atTrust(d), p.Hold.Exit
	switch {
	case p.Err != nil && trust:
		d.State, d.Why = contract.Unknown, "at Claude's trust dialog unless its process ended, and "+paneUnread(p.Err)
	case p.Err != nil:
		d.State, d.Why = contract.Unknown, "no session record, and whether its pane still runs "+paneUnread(p.Err)
	case p.Hold.Is == spec.HoldGone && trust:
		ended := "its process ended"
		if exit != nil {
			ended = fmt.Sprintf("its process exited %d", *exit)
		}
		d.State, d.Note = contract.StoppedUnexpectedly, ended+" before it had a conversation; "+d.Note
	case p.Hold.Is == spec.HoldGone && d.State == contract.StoppedUnexpectedly && exit != nil && *exit == 0:
		// A clean exit with no stand-down asked is the agent's own end, as the
		// plan reads it (#145), not a crash.
		d.State, d.Note = contract.Exited, "its process exited 0 on its own"
	case p.Hold.Is == spec.HoldHeld && !trust && young:
		d.State, d.Note = contract.Starting, ""
	case p.Hold.Is == spec.HoldHeld && !trust:
		d.State, d.Note = contract.WaitingOnYou, contract.AtDialog
	}
	return d
}

// paneUnread is who did not say whether a pane runs, and why.
func paneUnread(err error) string {
	if errors.Is(err, ErrPaneRow) {
		return err.Error()
	}
	return "the launcher could not say: " + err.Error()
}
