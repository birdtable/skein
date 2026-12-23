package cmd

// What a fleet's start, run by the app, came to for each agent: the results of its
// own --json answer, with why one failed from the ledger, which that answer
// gives only a token of.

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// startsAFleet is whether args is a fleet's start.
func startsAFleet(args []string) bool {
	up := names.Argv(names.Up)
	return len(args) >= len(up) && strings.Join(args[:len(up)], " ") == strings.Join(up, " ")
}

// startAnswer is what out, a start's --json answer, says of each agent, the
// fleet it is of, and false where it is no such answer.
func startAnswer(out string) (fleet string, agents []tui.AgentDid, ok bool) {
	var doc struct {
		Fleet  string
		Agents []struct{ Name, Result string }
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		return "", nil, false
	}
	results := map[string]tui.AgentResult{
		ui.ResultStarted: tui.AgentStarted, ui.ResultResumed: tui.AgentResumed,
		ui.ResultNotStarted: tui.AgentFailed, ui.ResultRefused: tui.AgentFailed,
	}
	for _, a := range doc.Agents {
		agents = append(agents, tui.AgentDid{Agent: a.Name, Result: results[a.Result]})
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
			if a.Result != tui.AgentFailed || l.Agent != a.Agent || l.At.Before(began) || l.Action == ledger.FailedAction && !startFailed(l.Reason) {
				continue
			}
			why, _, _ := strings.Cut(l.Reason, "\n")
			if l.Action == ledger.FailedAction {
				_, why, _ = strings.Cut(why, ": ")
			}
			agents[i].Why = why
		}
	}
}

// startedWhys reads those lines of fleet's ledger, none where it can't be read.
func startedWhys(s *appSource) func(fleet string, began time.Time) []ledger.Line {
	return func(fleet string, began time.Time) []ledger.Line {
		lines, _, err := ledger.ReadPick(s.d, fleet, spec.LedgerPick{Since: began, Actions: []string{ledger.FailedAction, ledger.Refused}})
		if err != nil {
			return nil // said as not read, agent by agent (R5)
		}
		return lines
	}
}
