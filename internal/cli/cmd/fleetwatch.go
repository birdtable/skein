package cmd

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// watchFleet is the Engine's worker's rounds: a round now, then one on
// each trigger, until ctx ends. The Engine runs one worker for a fleet, and
// ends them all when skein is replaced, to run them again from the new one.
func watchFleet(ctx context.Context, fl *crew) int { return watchMeasured(ctx, fl, nil) }

// watchMeasured is watchFleet with each round's cost kept in cost, from its
// start to its rows sent (roundcost.go); a nil cost keeps none.
func watchMeasured(ctx context.Context, fl *crew, cost *engine.Rounds) int {
	fl.AsRound()
	fl.roundLines()
	book := plan.LedgerOf(fl.Dirs, fl.Roster.Project)
	// whether the last round queued a start on memory, which Freed reads
	// memory only while it did, or on the machine's room, which another fleet's end wakes
	var onMemory, onRoom atomic.Bool
	// The roster's tree is a trigger too: a cap raised in skein.toml,
	// machine.toml or a kind's file starts what it queued, with nothing
	// else happening. Each round leaves the print of the tree it read.
	var printed atomic.Pointer[fingerprint.Print]
	printed.Store(fl.treePrint())
	// one timer for each rule on a clock and each agent, set again by every
	// round, so by the first from the record (fleetwatch_timers.go)
	clocks := newClocks(ctx, fl)
	// what the agents' transcripts say, put in the fleet's record for the spend an item's budget reads
	feed := newCapture(ctx, fl)
	triggers := []plan.Trigger{ledgerTrigger(ctx, fl, book, onRoom.Load, feedHeard(feed, clocks.heard)), clocks.timers.Trigger, clocks.turns.Trigger, clocks.turns.Folders, plan.Moves(watchPoll(), printed.Load, treeTold(ctx))}
	if m := machineOf(fl.Tree.Machine).Memory; m != nil && m.Available != "" {
		if floor, err := roster.ParseSize(m.Available); err == nil {
			triggers = append(triggers, plan.Freed(10*time.Second, MachineInfo, fl.Dirs.State, floor, onMemory.Load))
		}
	}
	ends := processEnds(ctx, fl.warn)
	if ends != nil {
		triggers = append(triggers, ends.Trigger)
	}
	// when this loop began, at a hand-over or a restart: its rounds tell no
	// red run from before it
	looping := fl.Now()
	// the lines the round before printed, which this one does not print again
	var told map[string]bool
	// the roster's standing against its origin, said when it changes
	var lag toldRoster
	// the rounds that left the roster clone behind for one cause, told to
	// the top agents from the third
	var stuck stuckRoster
	// the held notes each agent was nudged for, and what its rounds could not tell
	nudged, untold := map[string]int{}, &loop.Untold{}
	judged := judgedChecks{} // the scheduled checks not to ask about again
	planted := fl.planted    // fl is another each round
	// the slow work the rounds hand off, the Engine's prune: it runs beside
	// them, and the watch ends once it has
	bg := beside.New(ctx, fl.Dirs, fl.Roster.Project, fl.Now, fl.out().Info)
	defer bg.Wait()
	defer loop.TakeClosed(fl.Roster.Project)() // a clean stop's prune is its rounds' to start
	rows := rowsAfter(ctx, &fl, clocks.anchor)
	var rd *engine.Round
	// the rounds that fail one after another, said once and told once
	var failing failedRounds
	// what the last round of the whole fleet found of the host and of its
	// roster clone, which a round of some agents does not read again
	var aside []watch.Finding
	// what the last round that could not read contexts said of it
	var contexts toldContexts
	// finish applies p, a round's plan made in its turn, which release lets
	// go, and tells what the round found
	finish := func(ctx context.Context, wake plan.Wake, began time.Time, p plan.Plan, release func()) {
		why := wake.Why
		// a round that failed writes no line: its trigger is said in the
		// rounds the worker keeps, and its failure once (failedRounds)
		_ = ledger.AppendDone(ctx, fl.Dirs, ledger.Line{Project: fl.Roster.Project, Action: ledger.Watch, Reason: why, By: fl.By}) //nolint:errcheck // a lost line is lost
		to := fl.out()
		to.Log("")
		to.Log("%s", to.Note(clock.Stamp(fl.Now())+" "+why))
		told = fl.printRound(p, told)
		fl.watchEnds(ctx, ends)
		plan.Apply(ctx, p, fl.Agents, fl.World.Observed, hosted(Engine.Host, fl, fl.deps(ctx, nil)))
		clocks.parkUntaken(ctx, fl, p)
		before := maps.Clone(nudged)
		clocks.pruned(p.OnDiskFloor(), endRound(ctx, release, fl, nudged, p.OnDiskFloor(), bg))
		clocks.nudged(before, nudged, time.Now())
		rd.Step("feed")
		feedRound(ctx, feed, fl)
		rd.Step("report")
		// Stalls and waits, told to the lead and the operator:
		// the watch is the one caller of WatchRound.
		// It reads the status the plan was read from, not the fleet again.
		st := fl.report
		st.Agents = slices.Clone(st.Agents)
		if len(fl.of) == 0 {
			markDrift(ctx, fl.Roster, &st)
		}
		_, found, err := watchRound(ctx, fl.Roster, roundStatus{report: st, ok: true, from: looping, judged: judged}, spec.Channel.Notifier(machineOf(fl.Tree.Machine).NotifyURL()), fl.Now(), slices.Concat(outsideHolds(p, fl.Agents), aside))
		untold.Say(err, fl.warn, to.Info)
		contexts.say(fl, st.Unread)
		clocks.set(ctx, fl, wake, p, found, began)
		cost.Audit(clocks.found())
	}
	w := &plan.Watcher{Triggers: triggers, Rests: func(context.Context) bool { return fl.rests(cost) }, Aside: func(ctx context.Context, e plan.Event) bool { return clocks.upkeep(ctx, fl, e, bg) }, Gap: watchGap, AtOnce: func(ctx context.Context, e plan.Event) bool { return fl.atOnce(ctx, e) }, Every: func() time.Duration { return safetyEvery(fl) },
		Rounds: func(why string, p plan.Plan, err error) {
			onMemory.Store(p.OnMemory())
			onRoom.Store(p.OnMachineRoom())
			rd.Step("rows")
			rows(why, p, err)
			failing.round(ctx, fl, err)
			rd.Fail(err)
			rd.Waits(p.Waits())
			rd.EndIn(ctx)
		},
		Watchdog: plan.Watchdog(ctx, fl.Dirs.State, fl.Roster.Project, cmp.Or(fl.roundLimit, machineOf(fl.Tree.Machine).Engine.Rounds())), Round: func(ctx context.Context, wake plan.Wake) (plan.Plan, error) {
			why, began := wake.Why, time.Now()
			rd = cost.Start(why)
			if planted != nil {
				planted(ctx)
			}
			// The round's line is written in its turn, so a Command that
			// takes the turn after reading the line takes it after the round.
			turn := func() func() {
				rd.Step("turn")
				release, _ := loop.Turn(ctx, fl.Roster.Project) // a round runs only in the worker
				rd.Step("reading")
				return release
			}
			if len(wake.Agents) > 0 {
				rd.Step("reading")
			}
			if next, p, release, ok := planAgents(ctx, fl, wake.Agents, turn); ok {
				fl = next
				rd.Step("apply")
				finish(ctx, wake, began, p, release)
				return p, nil
			}
			// the roster clone fast-forwarded, the world read and the
			// plan made before the turn, and again in it only when a
			// Command applied something meanwhile
			rd.Step("repairs")
			step := roundRepairs(ctx, fl)
			applied, line, unread := step.Applied, step.Line, step.Unread
			aside = slices.Concat(hostFindings(ctx), stuck.note(step, fl.Roster, fl.Now()))
			rd.Step("reading")
			var p plan.Plan
			var code int
			var release func()
			fl, p, code, release = planRound(ctx, fl, turn)
			printed.Store(fl.treePrint())
			rd.Step("apply")
			if applied != "" {
				fl.out().Change("%s", applied)
			}
			lag.say(fl, line, unread)
			if code != 0 {
				release()
				clocks.again(wake)
				return p, roundFailed(p, code)
			}
			finish(ctx, wake, began, p, release)
			return p, nil
		}}
	_ = w.Run(ctx) //nolint:errcheck // it ends with ^C
	return ui.EndOn(fl.out(), ui.StoppedAt("the rounds stopped", names.Expand(names.Tool+" {up}")+" starts it again"))
}

// toldRoster is what the rounds last said of the roster's standing against
// its origin.
type toldRoster string

// say tells of a standing that is not the one last told: why it could not be
// read (unread), how it stands (line), or, with neither, in step again.
func (l *toldRoster) say(fl *crew, line, unread string) {
	if line+unread == string(*l) {
		return
	}
	*l = toldRoster(line + unread)
	switch {
	case unread != "":
		fl.warn("%s", rosterUnread(unread))
	case line != "":
		fl.warn("%s", line)
	default:
		fl.out().Info("roster is in step with its origin again")
	}
}

// toldContexts is what the rounds last said of contexts they could not read.
type toldContexts string

// say warns of what unread says of the contexts, where it is not what the
// round before said.
func (c *toldContexts) say(fl *crew, unread []string) {
	said := contextsUnread(unread)
	if said == string(*c) {
		return
	}
	if *c = toldContexts(said); said != "" {
		fl.warn("%s", said)
	}
}

// contextsUnreadPrefix starts each line that says contexts were not read.
const contextsUnreadPrefix = "the agents' contexts:"

// besideContexts is unread without its contexts' lines. No world holds a
// context, so one unread leaves the round's reading whole: each row says its
// own is unread.
func besideContexts(unread []string) []string {
	return slices.DeleteFunc(slices.Clone(unread), func(u string) bool { return strings.HasPrefix(u, contextsUnreadPrefix) })
}

// contextsUnread is what of unread says the agents' contexts were not read,
// which the watch says once: a round that reads none finds no warning.
func contextsUnread(unread []string) string {
	var said []string
	for _, u := range unread {
		if strings.HasPrefix(u, contextsUnreadPrefix) {
			said = append(said, u)
		}
	}
	return strings.Join(said, "; ")
}

// printQueued is the line for a queued or waiting agent, "held" for one a
// process outside skein holds: no room will free it.
func printQueued(to *look.Session, a plan.Action, told func(string) bool) {
	if a.Guard == guard.NameHolder {
		if told("held " + a.Agent + " " + a.Reason) {
			to.Info("%s%s%s", to.Column(to.Attn("held"), 13), to.Column(a.Agent, 20), a.Reason)
		}
		return
	}
	if line := fmt.Sprintf("queued %d %s %s%s%s", a.Position, a.Agent, a.Reason, a.Asked(), where(a)); told(line) {
		to.Info("%s%s%s%s%s", to.Column(to.Attn(a.QueuedAt()), 13), to.Column(a.Agent, 20), a.Reason, a.Asked(), where(a))
	}
}

// reread is fl with its roster read again, for a watch's round: a
// cap raised, an agent added or a key changed reaches the next round, not
// the next watch, with --past-limit and --account kept. A
// roster that does not read, or names another project, leaves fl as it was.
// It prints through a session of its own from here on (roundLines).
func reread(ctx context.Context, fl *crew) *crew {
	nfl, _, err := openFleetQuiet(ctx, fl.Dirs, fl.Roster.Path())
	switch {
	case err != nil:
		fl.warn("%s does not read: the rounds keep the roster they last read\n%v", fl.Roster.Path(), err)
		return fl
	case nfl.Roster.Project != fl.Roster.Project:
		fl.warn("%s now names fleet %s, not %s: the rounds keep the roster they last read", fl.Roster.Path(), nfl.Roster.Project, fl.Roster.Project)
		return fl
	}
	nfl.Watching, nfl.Taken, nfl.PastLimit, nfl.Account, nfl.Rows, nfl.DiskWaits, nfl.By, nfl.Mark = fl.Watching, fl.Taken, fl.PastLimit, fl.Account, fl.Rows, fl.DiskWaits, fl.By, fl.Mark
	nfl.turns, nfl.budgets = fl.turns, fl.budgets
	nfl.roundLines()
	return nfl
}

// safetyEvery is the time between fl's safety rounds: machine.toml's
// [engine] safety_round where it is set, plan.NoFloor where it is off, and
// else the roster's [sweep] every.
func safetyEvery(fl *crew) time.Duration {
	return safetyOf(machineOf(fl.Tree.Machine).Engine, fl.Roster)
}

// safetyOf is safetyEvery of the roster f on the machine whose [engine] e is.
func safetyOf(e roster.Engine, f *roster.Formation) time.Duration {
	every, set := e.SafetyRounds()
	switch {
	case !set:
		return f.SweepEvery()
	case every == 0:
		return plan.NoFloor
	}
	return every
}

// treePrint is the print of the tree fl was read from, nil where it has no
// tree.
func (fl *crew) treePrint() *fingerprint.Print {
	if fl.Tree == nil {
		return nil
	}
	p := fl.Tree.Fingerprint()
	return &p
}
