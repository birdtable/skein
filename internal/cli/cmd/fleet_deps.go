package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

// deps are Apply's, for this fleet.
func (fl *crew) deps(prompts map[string]string) plan.Deps {
	last := map[string]string{}
	if lines, _, err := ledger.Read(fl.Dirs, fl.Roster.Project); err == nil {
		for _, l := range lines {
			switch l.Action {
			case ledger.Queued:
				last[l.Agent] = l.Reason
			case ledger.Started, ledger.Resumed:
				delete(last, l.Agent)
			}
		}
	}
	return plan.Deps{Launcher: fl.Launcher, Runtime: spec.Wired.Runtime("").Maker.Make(proc.Alive, fl.Homes, GitRead),
		Provide: fl.Provide, Running: fl.launchCheck,
		Clone: fl.CloneRepo, Include: fl.Include, Arm: armClone,
		Spec:   func(a plan.Agent) (spec.StartSpec, error) { return fl.Spec(a, prompts[a.Name]) },
		Record: lifecycle.NewRecorder(spec.Wired).WithRoster(GitRead, fl.Roster.Path()).Record, Dirs: fl.Dirs,
		Launched: func(a plan.Agent, s string) error {
			err := writeLaunched(fl.Dirs, fl.Roster.Project, a.Name, s)
			if mark, ok := fl.Taken[a.Name]; ok {
				delete(fl.Taken, a.Name)
				if terr := inbox.TakeTo(fl.Dirs, fl.Roster.Project, a.Name, mark); terr != nil {
					err = errors.Join(err, fmt.Errorf("its inbox: marking the notes it started with taken: %w", terr))
				}
			}
			return err
		},
		Log: tee(plan.LedgerLog(fl.Dirs)), NewID: newID, Now: fleetNow, By: caller(), LastQueued: last,
		Queue: func(agent, why string, admitted bool) {
			kind := spool.QueueHeld
			if admitted {
				kind = spool.QueueAdmitted
			}
			_ = spool.Append(fl.Dirs, spool.Event{TS: fleetNow(), Project: fl.Roster.Project, Agent: agent, Kind: kind, Src: "reconcile", //nolint:errcheck // the run log holds it too
				Data: map[string]any{"why": why}})
		},
		Sleep: fl.sleep, Tell: plan.InboxTell(fl.Dirs, fl.Roster.Project, fleetNow),
		Park: fl.park,
		Woke: func(a plan.Agent) error {
			path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
			if err == nil {
				err = plan.LetGo(path, a.Name)
			}
			return err
		}}
}

// sleep stands a down for idling past its idle_timeout, one step a
// round, under the round's lock: first the stand-down request and the asleep hold;
// once it has settled, the close, by stop's own check (R3). A close refused
// over unsaved work lets the hold go, so it runs on as it was. A pane whose
// process has ended, asleep or on-demand, is closed: that ends nothing.
func (fl *crew) sleep(ctx context.Context, a plan.Agent, act plan.Action, o plan.Observed) (string, error) {
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err != nil {
		return "", err
	}
	switch {
	case o.Dead:
		if err := fl.Launcher.Close(ctx, o.Handle, time.Second); err != nil {
			return "", fmt.Errorf("closing its pane: %w", err)
		}
		logStopExit(fl, a.Name, ledger.Closed, "closed: its process had exited; left down until skein start", o.Exit)
		return "closed its pane, left down", nil
	case a.Stopped != "":
		// A stop's close, refused once, tried again now it has settled:
		// a refusal leaves it running and held down, as the stop's
		// own did, and marks the request, so it is tried once more only
		// after it has worked and gone idle again.
		r, err := standdown.Read(fl.Dirs, fl.Roster.Project, a.Name)
		if err != nil {
			return "", fmt.Errorf("reading its stand-down request: %w", err)
		}
		out := closeStopped(ctx, fl, stopping{name: a.Name, dir: workDir(fl, a), session: r.Session, r: r})
		switch {
		case out.closed:
			return out.said() + ", closed, held down", nil
		case out.code == ending.Code(ending.Refused):
			return "left running: " + out.why + " (R3)", nil
		}
		return "", errors.New(out.why)
	case !a.Asleep:
		session, _ := askedSession(fl, a.Name, workDir(fl, a), recordedSession(fl, a.Name, o))
		if session == "" {
			return "", fmt.Errorf("no session id is known for %s, so nothing can be asked of it", a.Name)
		}
		r, err := standdown.Ask(fl.Dirs, fl.Roster.Project, a.Name, session, caller(), fleetNow())
		if err != nil {
			return "", fmt.Errorf("writing the stand-down request: %w", err)
		}
		if err := plan.HoldAsleep(path, a.Name, caller(), fleetNow()); err != nil {
			return "", fmt.Errorf("holding it asleep: %w", err)
		}
		logStop(fl, a.Name, ledger.Requested, "asked by "+r.By+": "+act.Reason)
		return "asked to stand down, held asleep", nil
	}
	r, err := standdown.Read(fl.Dirs, fl.Roster.Project, a.Name)
	if err != nil {
		return "", fmt.Errorf("reading its stand-down request: %w", err)
	}
	out := closeStopped(ctx, fl, stopping{name: a.Name, dir: workDir(fl, a), session: r.Session, r: r})
	if out.closed {
		return out.said() + ", closed, asleep", nil
	}
	if out.code == ending.Code(ending.Refused) {
		if err := plan.LetGo(path, a.Name); err != nil {
			return "", fmt.Errorf("%s; and letting its asleep hold go: %w", out.why, err)
		}
		return "left running: " + out.why + " (R3)", nil
	}
	return "", errors.New(out.why)
}
