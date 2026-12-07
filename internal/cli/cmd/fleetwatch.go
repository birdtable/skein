package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// watch is up --apply --watch: a round now, then one on each trigger, and
// only one watch per project.
func watchFleet(ctx context.Context, fl *crew) int {
	fl.Watching = true
	runsFile, err := ledger.Path(fl.Dirs)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not tell where runs.jsonl is: %v", err))
	}
	lockFile, err := projectFile(fl.Dirs, fl.Roster.Project, "watch.lock")
	holds, herr := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err = cmp.Or(err, herr); err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	lock, held, err := plan.LockWatchAs(ctx, lockFile, fl.Now(), thisWatch(fl.Roster.Project))
	switch {
	case errors.Is(err, plan.ErrWatched):
		who := "another process"
		if held.PID > 0 {
			who = fmt.Sprintf("pid %d, since %s", held.PID, held.Since.Local().Format("2006-01-02 15:04"))
		}
		return ending.As(ending.Busy, ui.End(ui.Refused(fmt.Sprintf("%s's watch runs already (%s): stop it before starting another", fl.Roster.Project, who))))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("could not take %s: %v", lockFile, err))
	}
	defer lock.Release() //nolint:errcheck // the lock goes with the process anyway
	// --log's day log, taken under the lock: its file has one writer (#3527)
	defer WatchLog(fl.WatchLog)()
	// The roster is a trigger too: a cap raised in the file starts what it
	// queued, with nothing else happening.
	triggers := []plan.Trigger{plan.RunsChanged(statusPoll, runsFile), plan.Changed(statusPoll, fl.Roster.Path())}
	if m := fl.Tree.Machine.Memory; m != nil && m.Available != "" {
		if floor, err := machine.ParseSize(m.Available); err == nil {
			triggers = append(triggers, plan.Freed(10*time.Second, machineInfo, fl.Dirs.State, floor))
		}
	}
	// the lines the round before printed, which this one does not print again
	var told map[string]bool
	// the roster's standing against its origin, said when it changes
	lag := ""
	// this watch's standing against the installed skein, said when it changes (held: its line
	// in its lock), its CI runs' reads (#4209), and the held notes each agent was nudged for
	stale, ci, nudged := "", newCIWatch(), map[string]int{}
	// what the last watch round could not do, said once while it lasts: with
	// no engine a round tells nothing, and the next that reaches one tells it
	untold := ""
	w := &plan.Watcher{Triggers: triggers, Gap: watchGap, Rounds: rowsAfter(ctx, &fl),
		Round: func(ctx context.Context, why string) (plan.Plan, error) {
			// the roster clone fast-forwarded, the world read and the
			// plan made before the lock, and again under it only when another
			// command applied something meanwhile
			applied, line, unread := rosterCurrent(ctx, fl.Dirs, fl.Roster)
			mark := plan.MarkNow(runsFile, holds)
			fl = reread(fl)
			p, code := planFor(ctx, fl)
			// The round's line is written under its lock, so one that holds
			// the lock after reading the line holds it after the round.
			round := oneRound(ctx, fl.Dirs, fl.Roster.Project)
			if code == 0 && mark.Moved() {
				fl = reread(fl)
				p, code = planFor(ctx, fl)
			}
			_ = ledger.Append(fl.Dirs, ledger.Line{Project: fl.Roster.Project, Action: ledger.Watch, Reason: why, By: caller()}) //nolint:errcheck,contextcheck // a lost line is lost; ledger.Append is the surface's baselined call; the line takes ctx when it goes through the application (7.7 rule 7)
			if applied != "" {
				con.Change("%s", applied)
			}
			if line+unread != lag {
				switch {
				case unread != "":
					ui.Warn("%s", rosterUnread(unread))
				case line != "":
					ui.Warn("%s", line)
				default:
					con.Info("roster is in step with its origin again")
				}
				lag = line + unread
			}
			if now := watchStaleLine(fl.Dirs, fl.Roster.Project, held); now != stale {
				if now != "" {
					ui.Warn("%s", now)
				} else {
					con.Info("this watch runs the installed skein again")
				}
				stale = now
			}
			if code != 0 {
				_ = round.Release() //nolint:errcheck // the lock goes with the process anyway
				return p, fmt.Errorf("exit %d", code)
			}
			con.Log("")
			con.Log("%s", con.Note(clock.Stamp(fl.Now())+" "+why))
			told = printPlanSince(p, told)
			plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(nil)) //nolint:contextcheck // a start's wake line is written by ledger.Append, which takes no context
			endRound(round, fl, nudged)
			// Stalls and waits, told to the lead and the operator:
			// the watch is the one caller of WatchRound.
			// It reads the status the plan was read from, not the fleet again.
			st := fl.report
			st.Agents = slices.Clone(st.Agents)
			markDrift(fl.Roster, &st)
			_, err := watchRound(ctx, fl.Roster, st, true, spec.Channel.Notifier(fl.Tree.Machine.NotifyURL()), fl.Now(), slices.Concat(outsideHolds(p, fl.Agents), hostFindings(ctx), ci.round(ctx, fl)))
			if now := errLine(err); now != untold {
				if now != "" {
					ui.Warn("the watch's stall and wait round: %s; a later round tells what this one could not", now)
				} else {
					con.Info("the watch's stall and wait round tells again")
				}
				untold = now
			}
			return p, nil
		}}
	_ = w.Run(ctx) //nolint:errcheck // it ends with ^C
	return ui.End(ui.StoppedAt("the watch stopped", names.Expand(names.Tool+" {up} --apply --watch")+" starts it again"))
}

// printQueued is the line for a queued or waiting agent, "held" for one a
// process outside skein holds: no room will free it.
func printQueued(a plan.Action, told func(string) bool) {
	if a.Guard == guard.NameHolder {
		if told("held " + a.Agent + " " + a.Reason) {
			con.Info("%s%s%s", con.Column(con.Attn("held"), 13), con.Column(a.Agent, 20), a.Reason)
		}
		return
	}
	if line := fmt.Sprintf("queued %d %s %s%s%s", a.Position, a.Agent, a.Reason, a.Asked(), where(a)); told(line) {
		con.Info("%s%s%s%s%s", con.Column(con.Attn("queued "+ordinal(a.Position)), 13), con.Column(a.Agent, 20), a.Reason, a.Asked(), where(a))
	}
}

// reread is fl with its roster read again, for a watch's round: a
// cap raised, an agent added or a key changed reaches the next round, not
// the next watch, with --past-limit and --account kept. A
// roster that does not read, or names another project, leaves fl as it was.
func reread(fl *crew) *crew {
	nfl, _ := openFleet(fl.Dirs, fl.Roster.Path())
	switch {
	case nfl == nil:
		ui.Warn("%s does not read: the watch keeps the roster it last read", fl.Roster.Path())
		return fl
	case nfl.Roster.Project != fl.Roster.Project:
		ui.Warn("%s now names project %s, not %s: the watch keeps the roster it last read", fl.Roster.Path(), nfl.Roster.Project, fl.Roster.Project)
		return fl
	}
	nfl.Watching, nfl.Taken, nfl.PastLimit, nfl.Account, nfl.Rows = fl.Watching, fl.Taken, fl.PastLimit, fl.Account, fl.Rows
	return nfl
}
