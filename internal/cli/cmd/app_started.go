package cmd

// What a start or a fleet's stop, run by the app, came to for each agent: the results of its
// own --json answer, with why one failed from the ledger, which that answer
// gives only a token of.

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// saysPerAgent is whether args is a start, of a fleet or of one agent, or a
// fleet's stop: a run whose --json answer says what came of each agent.
func saysPerAgent(args []string) bool {
	return slices.ContainsFunc([]string{names.Up, names.Down, names.Start}, func(verb string) bool {
		line := names.Argv(verb)
		return len(args) >= len(line) && slices.Equal(args[:len(line)], line)
	})
}

// startAnswer is what out, a start's or a stop's --json answer, says of each agent, the
// fleet it is of, and false where it is no such answer.
func startAnswer(out string) (fleet string, agents []tui.AgentDid, ok bool) {
	var doc struct {
		Fleet  string
		Agents []struct{ Name, Result, Reason string }
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		return "", nil, false
	}
	results := map[string]tui.AgentResult{
		ui.ResultStarted: tui.AgentStarted, ui.ResultResumed: tui.AgentResumed,
		ui.ResultNotStarted: tui.AgentFailed, ui.ResultRefused: tui.AgentFailed,
		ui.ResultStopped: tui.AgentDown, ui.ResultNotStopped: tui.AgentKept,
	}
	for _, a := range doc.Agents {
		did := tui.AgentDid{Agent: a.Name, Result: results[a.Result]}
		if a.Reason == string(reasons.CauseUnsavedWork) {
			did.Why = unsavedLead
		}
		agents = append(agents, did)
	}
	return doc.Fleet, agents, true
}

// wordsOf is errs, where a --json run says its lines, without the reason line
// it ends on, which is for a program.
func wordsOf(errs string) string {
	errs = strings.TrimSpace(errs)
	if at := strings.LastIndex(errs, "\n"); strings.HasPrefix(errs[at+1:], "reason: ") {
		return errs[:max(at, 0)]
	}
	return errs
}

// whysOf puts in each of agents that failed why, from the newest of lines, the
// ledger's since the start began. One the ledger has no line of keeps none.
func whysOf(agents []tui.AgentDid, lines []ledger.Line, began time.Time) {
	for i, a := range agents {
		for _, l := range lines {
			if a.Result != tui.AgentFailed || l.Action == ledger.RefusedStop || l.Agent != a.Agent || l.At.Before(began) || l.Action == ledger.FailedAction && !startFailed(l.Reason) {
				continue
			}
			why, _, _ := strings.Cut(l.Reason, "\n")
			if l.Action == ledger.FailedAction {
				_, why, _ = strings.Cut(why, ": ")
			}
			agents[i].Why = why
		}
		if a.Result == tui.AgentKept {
			agents[i].Why = keptWhy(a, lines, began)
		}
	}
}

// unsavedLead opens why an agent with unsaved work stayed up.
const unsavedLead = "has unsaved work"

// keptWhy is why a, which a stop left running, stayed up: unsaved work or
// not, then the newest refusal since began, as the stop check answered it.
func keptWhy(a tui.AgentDid, lines []ledger.Line, began time.Time) string {
	why := ""
	for _, l := range lines {
		if l.Agent == a.Agent && l.Action == ledger.RefusedStop && !l.At.Before(began) {
			why, _, _ = strings.Cut(strings.TrimPrefix(l.Reason, "refused stop: "), "\n")
		}
	}
	switch lead := cmp.Or(a.Why, "didn't stand down"); {
	case why != "":
		return lead + ": " + strings.TrimRight(why, ".")
	case a.Why != "":
		return a.Why
	}
	return "" // said as not read (R5)
}

// startedWhys reads those lines of fleet's ledger, none where it can't be read.
func startedWhys(s *appSource) func(fleet string, began time.Time) []ledger.Line {
	return func(fleet string, began time.Time) []ledger.Line {
		lines, _, err := ledger.ReadPick(s.d, fleet, spec.LedgerPick{Since: began, Actions: []string{ledger.FailedAction, ledger.Refused, ledger.RefusedStop}})
		if err != nil {
			return nil // said as not read, agent by agent (R5)
		}
		return lines
	}
}

// work is what of the work of fleet's agents is not saved, as their
// worktrees read: none where the fleet could not be read, so that each is unread.
func (s *appSource) work(ctx context.Context, fleet string) []tui.Work {
	rd, err := s.reader()
	if err != nil {
		return nil
	}
	snap, err := rd.Snapshot(ctx, fleet, time.Time{})
	if err != nil {
		return nil
	}
	return workOf(snap.Agents)
}

// workOf is that of agents, one that runs told from one that is down. One whose
// state was not read is left out, as neither.
func workOf(agents []api.Agent) []tui.Work {
	var out []tui.Work
	for _, a := range agents {
		stands := a.Standing()
		if a.Kind != declaredKind || stands == api.StandingUnread {
			continue
		}
		w := tui.Work{Agent: a.Name, Down: stands != api.StandingRunning}
		if a.Git != nil {
			w.Dirty, w.Unpushed = a.Git.Dirty, a.Git.Unpushed
		}
		out = append(out, w)
	}
	return out
}
