package cmd

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/watch"
)

// sentCheck begins the reason of the ledger's line for a check's note.
const sentCheck = "scheduled check "

// A dueCheck is an agent's one-shot whose time has come, with the events it
// is judged by.
type dueCheck struct {
	agent string
	check watch.Check
	mine  []spec.SpoolEvent
	// before is the events with no row, listed before mine were read
	before statusread.Unsent
}

// settleAfter is how long past its time a check not missed is still asked
// about: an end of its session may be on its way.
const settleAfter = time.Minute

// judgedChecks is the checks a fleet's loop has judged, sent, done or not
// missed, which it does not ask about again: the answer stays. It is the
// process's, so a restart asks once for each. A nil one keeps nothing.
type judgedChecks map[checkKey]bool

// checkKey is one setting of an agent's check.
type checkKey struct {
	agent, id string
	set       int64
}

func (c dueCheck) key() checkKey { return checkKey{c.agent, c.check.ID, c.check.Set.UnixNano()} }

func (j judgedChecks) keep(c dueCheck) {
	if j != nil {
		j[c.key()] = true
	}
}

// forget drops the checks set before oldest, which no round's events reach.
func (j judgedChecks) forget(oldest time.Time) {
	maps.DeleteFunc(j, func(k checkKey, _ bool) bool { return k.set < oldest.UnixNano() })
}

// gatherChecks keeps agent's one-shots that are due, and sets a clock for
// each still ahead, so its round does not wait for the next one.
func (g *fleet) gatherChecks(agent string, mine []spec.SpoolEvent, now time.Time) {
	for _, c := range watch.Checks(mine) {
		if c.At.After(now) {
			g.clocks = append(g.clocks, spec.Clocked{Agent: agent, Rule: spec.ClockNote, Ref: "check " + c.ID, At: c.At, Why: agent + "'s scheduled check comes due"})
			continue
		}
		g.checks = append(g.checks, dueCheck{agent: agent, check: c, mine: mine})
	}
}

// sendChecks holds, for each due check its session was not running for, one
// note with the check's prompt, which wakes a paused agent. A stand-down or
// a stop since the check was set drops it. What can't be read sends nothing,
// and a later round asks again. A check in judged is not asked about.
func sendChecks(ctx context.Context, f *roster.Formation, d paths.Dirs, due []dueCheck, judged judgedChecks, now time.Time) {
	due = slices.DeleteFunc(slices.Clone(due), func(c dueCheck) bool { return judged[c.key()] })
	if len(due) == 0 {
		return
	}
	stops, err := holdsOf(d, f.Project).ReadStoppedIn(ctx)
	if err != nil {
		return
	}
	// a held one is not judged: an agent started again is still owed it
	due = slices.DeleteFunc(due, func(c dueCheck) bool {
		s, held := stops[c.agent]
		return held && (s.Reason != plan.Parked || strings.HasPrefix(s.For, plan.StoodDownBy))
	})
	if len(due) == 0 {
		return
	}
	since := due[0].check.Set
	for _, c := range due {
		if c.check.Set.Before(since) {
			since = c.check.Set
		}
	}
	lines, bad, err := ledger.ReadPick(d, f.Project, spec.LedgerPick{Since: since, Actions: []string{ledger.Closed, ledger.Parked, ledger.Sent}})
	if err != nil {
		return
	}
	for _, c := range due {
		switch done, paused := c.since(lines); {
		case done:
			judged.keep(c)
		case c.check.Missed(c.mine, paused):
			if postCheck(ctx, f, d, c, now) {
				judged.keep(c)
			}
		case bad == 0 && c.settled(d, f.Project, now):
			judged.keep(c)
		}
	}
}

// settled is whether nothing of c's session running at its time is still to
// come: its time is settleAfter past, and no event of it waited for a row
// before mine were read, nor does now. One taken in between is in neither
// mine nor the later list.
func (c dueCheck) settled(d paths.Dirs, project string, now time.Time) bool {
	return now.Sub(c.check.At) >= settleAfter && c.before.None(c.agent, c.check.Session) &&
		statusread.ReadUnsent(d.State, project, now).None(c.agent, c.check.Session)
}

// since reads the ledger's lines of c's agent since its check was set: done
// where it stood down or was sent the check already, and when it was paused.
func (c dueCheck) since(lines []ledger.Line) (done bool, paused []time.Time) {
	for _, l := range lines {
		if l.Agent != c.agent || l.At.Before(c.check.Set) {
			continue
		}
		switch {
		case l.Action == ledger.Parked:
			paused = append(paused, l.At)
		case l.Action == ledger.Closed, l.Action == ledger.Sent && l.Reason == sentCheck+c.check.ID:
			done = true
		}
	}
	return done, paused
}

// postCheck holds c's note, once by its id, and writes its line. It is
// false where the note is not held.
func postCheck(ctx context.Context, f *roster.Formation, d paths.Dirs, c dueCheck, now time.Time) bool {
	id := "cron-" + c.check.ID
	text := fmt.Sprintf("Your scheduled check was due at %s, with your session closed: %s", c.check.At.UTC().Format("2006-01-02 15:04Z"), c.check.Prompt)
	if inbox.Long(text) {
		path, err := inbox.KeepBody(ctx, d, f.Project, c.agent, id, text)
		if err != nil {
			return false
		}
		text = inbox.Pointer(text, path)
	}
	if inbox.Post(ctx, d, f.Project, c.agent, inbox.Note{ID: id, At: now, From: "skein", Text: text}) != nil {
		return false
	}
	_ = ledger.AppendDone(ctx, d, ledger.Line{At: now, Project: f.Project, Agent: c.agent, Action: ledger.Sent, Reason: sentCheck + c.check.ID, By: callerOf(ctx)}) //nolint:errcheck // the note is held once by its id
	return true
}
