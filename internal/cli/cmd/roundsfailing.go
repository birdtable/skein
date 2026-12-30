package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// roundsFailingTold is how many rounds in a row fail before the roster's
// top agents are told: a reading that fails once, a launcher's list cut
// short, has come back by then.
const roundsFailingTold = 3

// failedRounds is a watch's rounds that fail one after another: the first
// one's time, how many, and the reason said last. On 15 Dec a fleet's
// worker failed 180 rounds in 30 minutes on an expired launcher sign-in,
// each saying why and writing a watch line; now the reason is said once,
// again only when it changes, and the top agents are told once a spell.
type failedRounds struct {
	since      time.Time
	rounds     int
	said, told ui.Told
}

// round counts a round that ended with err, nil for one that ran: it says
// a new reason once, says the rounds run again after a spell, and from
// roundsFailingTold rounds in a row tells the roster's top agents, once a
// spell, through the watch's notices.
func (k *failedRounds) round(ctx context.Context, fl *crew, err error) {
	if ctx.Err() != nil {
		return // the watch is ending, and its round with it
	}
	k.said.Tell(fl.out(), err, "the fleet's rounds fail, and each round tries again: %s", "the fleet's rounds run again")
	if err == nil {
		k.since, k.rounds = time.Time{}, 0
		return
	}
	if k.rounds == 0 {
		k.since = fl.Now()
	}
	k.rounds++
	tops := topAgents(fl.Roster)
	if k.rounds < roundsFailingTold || len(tops) == 0 {
		return
	}
	_, err = roundsFailingWatch(ctx, fl, watch.RoundsFinding(tops, k.since, err.Error()))
	k.told.Tell(fl.out(), err, "the top agents are not told the rounds fail, and the next round tries again: %s", "the top agents are told the rounds fail")
}

// roundsFailingWatch tells f alone, a round that read nothing else: every
// other notice stays as it was (watch.Deps.Only), for the round that reads
// the fleet again to close.
func roundsFailingWatch(ctx context.Context, fl *crew, f watch.Finding) ([]watch.Sent, error) {
	now, st := fl.Now(), fl.Dirs.State
	return loop.Watch(ctx, fl.Dirs, fl.Roster.Project, []watch.Finding{f}, loop.Outside{Notifier: spec.Channel.Notifier(machineOf(fl.Tree.Machine).NotifyURL()),
		Waits: engineKept(st), Events: engineEvents(st), Notices: engineNotices(st), Notify: fl.Roster.Notify,
		Unattended: lifecycle.Unattended(fl.Roster, fl.Dirs, now, phaseSource), Only: true}, now)
}

// runlogStuck tells the leads of who, whose run-log lines wait, or the
// roster's top agents where none has a lead there.
func runlogStuck(fl *crew) func(context.Context, []string, time.Time, string) error {
	return func(ctx context.Context, who []string, since time.Time, why string) error {
		var leads []string
		for _, name := range who {
			if a, ok := fl.Roster.Agent(name); ok && a.Parent() != roster.Operator && !slices.Contains(leads, a.Parent()) {
				leads = append(leads, a.Parent())
			}
		}
		if len(leads) == 0 {
			leads = topAgents(fl.Roster)
		}
		_, err := roundsFailingWatch(ctx, fl, watch.RunLogFinding(leads, since, why))
		return err
	}
}

// roundFailed is a failed round's error: what p could not read, which the
// plan names where nothing could be planned, or the code alone.
func roundFailed(p plan.Plan, code int) error {
	if p.Unread != "" {
		return errors.New("nothing can be planned: " + p.Unread)
	}
	return fmt.Errorf("exit %d", code)
}
