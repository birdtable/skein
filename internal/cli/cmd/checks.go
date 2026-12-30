package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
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
// and a later round asks again.
func sendChecks(ctx context.Context, f *formation.Formation, d paths.Dirs, due []dueCheck, now time.Time) {
	if len(due) == 0 {
		return
	}
	since := due[0].check.Set
	for _, c := range due {
		if c.check.Set.Before(since) {
			since = c.check.Set
		}
	}
	lines, _, err := ledger.ReadPick(d, f.Project, spec.LedgerPick{Since: since, Actions: []string{ledger.Closed, ledger.Parked, ledger.Sent}})
	if err != nil {
		return
	}
	stops, err := holdsOf(d, f.Project).ReadStoppedIn(ctx)
	if err != nil {
		return
	}
	for _, c := range due {
		if s, held := stops[c.agent]; held && (s.Reason != plan.Parked || strings.HasPrefix(s.For, plan.StoodDownBy)) {
			continue
		}
		if done, paused := c.since(lines); !done && c.check.Missed(c.mine, paused) {
			postCheck(ctx, f, d, c, now)
		}
	}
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

// postCheck holds c's note, once by its id, and writes its line.
func postCheck(ctx context.Context, f *formation.Formation, d paths.Dirs, c dueCheck, now time.Time) {
	id := "cron-" + c.check.ID
	text := fmt.Sprintf("Your scheduled check was due at %s, with your session closed: %s", c.check.At.UTC().Format("2006-01-02 15:04Z"), c.check.Prompt)
	if inbox.Long(text) {
		path, err := inbox.KeepBody(ctx, d, f.Project, c.agent, id, text)
		if err != nil {
			return
		}
		text = inbox.Pointer(text, path)
	}
	if inbox.Post(ctx, d, f.Project, c.agent, inbox.Note{ID: id, At: now, From: "skein", Text: text}) != nil {
		return
	}
	_ = ledger.AppendDone(ctx, d, ledger.Line{At: now, Project: f.Project, Agent: c.agent, Action: ledger.Sent, Reason: sentCheck + c.check.ID, By: callerOf(ctx)}) //nolint:errcheck // the note is held once by its id
}
