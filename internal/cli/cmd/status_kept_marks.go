package cmd

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/bareclone"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/step"
	"golang.org/x/sync/errgroup"
)

// markKept marks the report taken from the Engine's reading as a live read
// marks its own (readStatus's and ReadStatus's marks, in their order),
// the agents' Engine rows among them: the reading holds the worker's build,
// not each agent's row as the Engine holds it now. The git checks are apart
// (markKeptGit), as the last.
func markKept(ctx context.Context, d paths.Dirs, f *roster.Formation, r *StatusReport) {
	sr := statusRead{dirs: d}
	statusStep("the Engine's rows", func() {
		r.Unread = append(r.Unread, r.withHooks(sr.markEngine(ctx, f, sr.channel(len(f.Agents)+len(f.Kinds), f.Notify.TellsNoPerson()), r))...)
		markHeldStarts(r) // the round that built the reading read each pane
	})
	statusStep("the clones", func() {
		r.Sync = slices.Concat(fetchFailuresOf(cloneDirs(d, f)), bareclone.Lines(ctx, GitWrite, cloneDirs(d, f)))
	})
	r.Tiers = f.NoTiers()
	statusStep("the notes held", func() { markHeld(f, r) })
	statusStep("the stops", func() { //nolint:contextcheck // reads the stop files, as readStatus's same call does
		if err := markAsleep(f, r); err != nil {
			r.Unread = append(r.Unread, "the stops that keep agents off: "+err.Error())
		}
	})
	statusStep("the accounts", func() {
		if found, _, _, err := machineHomesIn(ctx, d); err == nil {
			for i := range r.Agents {
				r.Agents[i].Account, r.Agents[i].Note, r.Agents[i].limitUntil = accountOf(found, r.Agents[i].Home, r.Agents[i].Note, fleetNow())
			}
		}
	})
	statusStep("the focus", func() { markTalking(f, r, fleetNow()) })
	statusStep("the config", func() { markDrift(ctx, f, r) })
	statusStep("the queued", func() {
		observe.MarkQueued(d, f.Project, r.Agents, queuedRow)
		markAsked(f, r)
	})
	statusStep("the refused calls", func() {
		r.Unread = append(r.Unread, observe.MarkDenied(d, f.Project, fleetNow(), r.Agents, func(a *AgentStatus) (string, *[]observe.Denial) { return a.Name, &a.Denied })...)
	})
	statusStep("Orca", func() { markOrca(ctx, d, f, r) })
}

// queuedRow is a as observe.MarkQueued takes a row.
func queuedRow(a *AgentStatus) (name string, gone bool, state, why, note *string) {
	return a.Name, a.gone, &a.State, &a.Why, &a.Note
}

// statusStep runs one step of status's own, its time said under --debug.
func statusStep(what string, run func()) {
	defer runcost.Trace("step status " + what)()
	run()
}

// markHeld has each agent's note say the notes held for it now, in place of
// those the round that built the reading found (statusread's report says them
// as it is built): one is held, and one delivered, between two rounds.
func markHeld(f *roster.Formation, r *StatusReport) {
	now := fleetNow()
	for i := range r.Agents {
		a := &r.Agents[i]
		note := lifecycle.WithoutHeld(a.Note)
		note = lifecycle.WithRunningHeld(r.dirs, note, f.Project, a.Name, contract.State(a.State).Running(), now)
		note = lifecycle.WithHeld(note, lifecycle.HeldFor(r.dirs, f.Project, a.Name, now))
		a.Note = lifecycle.WithWaiting(note, r.dirs, f.Project, a.Name)
	}
}

// keptGitWithin bounds the git checks status makes beside the Engine's
// reading, or what is left of answerWithin where that is less: with the
// processor full each git takes seconds, and the answer is due.
var keptGitWithin = 1500 * time.Millisecond //nolint:gochecknoglobals // a test's bound

// markKeptGit notes the roster's lag and each clone whose pushes miss the
// armed hooks, both at once. A check keptGitWithin cuts off is unread, never
// in step or armed (R5).
func markKeptGit(ctx context.Context, d paths.Dirs, f *roster.Formation, r *StatusReport) {
	within := keptGitWithin
	if by, ok := ctx.Deadline(); ok {
		within = max(0, min(within, time.Until(by).Round(100*time.Millisecond)))
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	cut := "git did not answer within " + within.String()
	if within == 0 {
		cut = "no time was left to ask git"
	}
	var lag, armed string
	var g errgroup.Group
	g.Go(step.Guard(ctx, func() error {
		r.Roster, lag = rosterStated(ctx, d, f)
		if ctx.Err() != nil && r.Roster == "" {
			lag = cut
		}
		return nil
	}))
	g.Go(step.Guard(ctx, func() error {
		r.Unarmed = lifecycle.PointsOffWired(ctx, f.ClonesIn(d))
		if ctx.Err() != nil {
			armed = "whether each clone's pushes run the armed hooks: " + cut
		}
		return nil
	}))
	if err := g.Wait(); err != nil { // only a panic, which has ended the step
		lag, armed = err.Error(), ""
	}
	if lag != "" {
		r.Unread = append(r.Unread, rosterUnread(lag))
	}
	if armed != "" {
		r.Unread = append(r.Unread, armed)
	}
}
