package root

// An agent's verb run with --apply --json: what it came to for each agent,
// as one object once the run ends. A dry run's --json stays the plan.

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	reasonwords "github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// agentVerbs are the commands that act on agents, whose --apply --json
// answers what came of each.
func agentVerbs() []string {
	return []string{names.Up, names.Start, names.Run, names.Stop, names.Down, names.Park, names.Send, names.Release}
}

// reporting is whether this run answers with agentDoc once it ends, and
// verb and named the agent's verb it ran and the one agent it named, "" for
// a run of the fleet.
var (
	reporting   bool   //nolint:gochecknoglobals // one run's, as ui.Ended is
	verb, named string //nolint:gochecknoglobals // as above
)

// wireAgentJSON gives each agent's verb under root its --json, where it has
// none, and the answer of an apply run with it.
func wireAgentJSON(root *cobra.Command) {
	for _, c := range root.Commands() {
		if slices.Contains(agentVerbs(), c.Name()) && c.RunE != nil {
			agentJSON(c)
		}
	}
}

// agentJSON wraps c's run: with --json and no dry run, the person's lines
// go to stderr, the command runs as it does without --json, and the run's
// end prints agentDoc on stdout (sayAgents).
func agentJSON(c *cobra.Command) {
	if c.Flags().Lookup("json") == nil {
		c.Flags().Bool("json", false, "With --apply, emit what came of each agent in the machine-readable form, once the run ends")
	}
	run := c.RunE
	c.RunE = func(c *cobra.Command, args []string) error {
		asJSON, _ := c.Flags().GetBool("json") //nolint:errcheck // the flag is defined above
		if !asJSON || cmd.Console().DryRun() {
			return run(c, args)
		}
		// the command's own --json is its plan's, a dry run's: off for the apply
		_ = c.Flags().Set("json", "false") //nolint:errcheck // a bool flag takes "false"
		reporting, verb, named = true, c.Name(), ""
		if len(args) > 0 {
			named = args[0]
		}
		var err error
		_, errOut := cmd.Console().Passthrough()
		cmd.Console().Capture(errOut, func() { err = run(c, args) })
		return err
	}
}

// An agentLine is one agent's in agentDoc: its result, a word of
// ui.Results, and its reason and retry, null where it has none.
type agentLine struct {
	Name   string  `json:"name"`
	Result string  `json:"result"`
	Reason *string `json:"reason"`
	Retry  *string `json:"retry"`
}

// agentDoc is an agent's verb's --apply --json answer: the fleet, each
// agent's line, the run's own reason and retry where it failed (the token
// its last line on stderr names), and its ending, word and code.
type agentDoc struct {
	Fleet  string      `json:"fleet"`
	Agents []agentLine `json:"agents"`
	Reason *string     `json:"reason"`
	Retry  *string     `json:"retry"`
	Ending ending.Told `json:"ending"`
}

// agentsOf is the answer of a run that exited code, with outcomes told of
// fleet and the run's token, "" for none.
func agentsOf(fleet string, outcomes []ui.Outcome, run reasons.Token, code int) agentDoc {
	d := agentDoc{Fleet: fleet, Agents: []agentLine{}, Ending: ending.Tell(code)}
	for _, o := range outcomes {
		l := agentLine{Name: o.Name, Result: o.Result}
		l.Reason, l.Retry = said(o.Reason)
		d.Agents = append(d.Agents, l)
	}
	d.Reason, d.Retry = said(run)
	return d
}

// resultFor is what a run of verb for one agent came to, where the command
// told none itself: by whether it exited 0, and a start the run's token
// says queued.
func resultFor(verb string, code int, run reasons.Token) string {
	ok := code == 0
	switch verb {
	case names.Start, names.Run, names.Up:
		switch {
		case run == reasons.CauseQueued:
			return ui.ResultQueued
		case ok:
			return ui.ResultStarted
		}
		return ui.ResultNotStarted
	case names.Stop, names.Down:
		if ok {
			return ui.ResultStopped
		}
		return ui.ResultNotStopped
	case names.Park:
		if ok {
			return ui.ResultParked
		}
	case names.Send, names.Release:
		if ok {
			return ui.ResultSent
		}
		if verb == names.Send {
			return ui.ResultHeld // a send that did not wake its agent leaves the note in its inbox
		}
	}
	return ui.ResultRefused
}

// said is t and its retry as agentDoc carries them: both null for no token.
func said(t reasons.Token) (*string, *string) {
	if t == "" {
		return nil, nil
	}
	tok, retry := string(t), reasonwords.RetryOf(t).String()
	return &tok, &retry
}

// sayAgents prints the run's agentDoc on stdout, where this run answers
// with one, its run token the one reasonLine names.
func sayAgents(code int) {
	if !reporting {
		return
	}
	run := runToken(code, ui.Ended, ui.Cause, ui.Passed)
	outcomes := ui.Outcomes
	if len(outcomes) == 0 && named != "" {
		outcomes = []ui.Outcome{{Name: named, Result: resultFor(verb, code, run), Reason: run}}
	}
	b, err := json.MarshalIndent(agentsOf(ui.Fleet, outcomes, run, code), "", "  ")
	if err != nil {
		return
	}
	out, _ := cmd.Console().Passthrough()
	_, _ = fmt.Fprintln(out, string(b)) //nolint:errcheck // a stdout that fails has no one to tell
}
