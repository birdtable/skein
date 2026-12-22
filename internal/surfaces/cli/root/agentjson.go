package root

// An agent's verb run with --json: what it came to for each agent, as one
// object once the run ends. A dry run of up or start, which print a plan,
// answers with the plan.

import (
	"cmp"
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

// agentVerbs are the commands that act on agents, whose --json answers what
// came of each.
func agentVerbs() []string {
	return []string{names.Up, names.Start, names.Run, names.Stop, names.Down, names.Park, names.Send, names.Release}
}

// An asking is a run that answers with agentDoc once it ends (on): the
// agent's verb it ran, whether dry, and the one agent it named, "" for a run
// of the fleet or of no agent.
type asking struct {
	on, dry     bool
	verb, named string
}

var answering asking //nolint:gochecknoglobals // one run's, as ui.Ended is

// wireAgentJSON gives each agent's verb under root its --json, where it has
// none, and the answer of a run with it.
func wireAgentJSON(root *cobra.Command) {
	for _, c := range root.Commands() {
		if slices.Contains(agentVerbs(), c.Name()) && c.RunE != nil {
			agentJSON(c)
		}
	}
}

// agentJSON wraps c's run: with --json the person's lines go to stderr, the
// command runs as it does without --json, and the run's end prints agentDoc
// on stdout (sayAgents). A dry run of a command with a --json of its own
// prints that, its plan.
func agentJSON(c *cobra.Command) {
	plans := c.Flags().Lookup("json") != nil
	if !plans {
		c.Flags().Bool("json", false, "Emit what came of each agent in the machine-readable form, once the run ends")
	}
	run := c.RunE
	c.RunE = func(c *cobra.Command, args []string) error {
		asJSON, _ := c.Flags().GetBool("json") //nolint:errcheck // the flag is defined above
		// withApply, inside run, is what makes a run without --apply a dry one
		f := c.Flags().Lookup("apply")
		dry := f == nil || !f.Changed || cmd.Console().DryRun()
		if !asJSON || dry && plans {
			return run(c, args)
		}
		// the command's own --json is its plan's, a dry run's: off for the apply
		_ = c.Flags().Set("json", "false") //nolint:errcheck // a bool flag takes "false"
		answering = asking{on: true, dry: dry, verb: c.Name(), named: namedBy(c, args)}
		var err error
		_, errOut := cmd.Console().Passthrough()
		cmd.Console().Capture(errOut, func() { err = run(c, args) })
		return err
	}
}

// misread is the answer of a line the command tree refused, a flag it does
// not have or an argument too few, whose command so never ran: an agent's
// verb that asks for --json before any -- answers with agentDoc, of no agent,
// since none was acted on. The zero asking for any other line.
func misread(root *cobra.Command, args []string) asking {
	c, rest, err := root.Find(args)
	if err != nil || !slices.Contains(agentVerbs(), c.Name()) {
		return asking{}
	}
	if i := slices.Index(rest, "--"); i >= 0 {
		rest = rest[:i]
	}
	if !slices.Contains(rest, "--json") && !slices.Contains(rest, "--json=true") {
		return asking{}
	}
	return asking{on: true, verb: c.Name()}
}

// namedBy is the one agent c's run with args is of, and "" for none: run
// names a kind, and a send that lists or takes back notes sends nothing.
func namedBy(c *cobra.Command, args []string) string {
	if len(args) != 1 && c.Name() != names.Send || c.Name() == names.Run {
		return ""
	}
	for _, f := range []string{"held", "withdraw"} {
		if c.Flags().Changed(f) {
			return ""
		}
	}
	return args[0]
}

// An agentLine is one agent's in agentDoc: its result, a word of
// ui.Results, and its reason and retry, null where it did what was asked.
type agentLine struct {
	Name   string  `json:"name"`
	Result string  `json:"result"`
	Reason *string `json:"reason"`
	Retry  *string `json:"retry"`
}

// agentDoc is an agent's verb's --json answer: the fleet, each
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

// resultFor is what the run a for one agent came to, where the command told
// none itself: by whether it exited 0, and a start the run's token says
// queued.
func resultFor(a asking, code int, run reasons.Token) string {
	ok := code == 0
	if ok && a.dry && run == "" {
		return ui.ResultPlanned
	}
	switch a.verb {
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

// outcomesOf is what the run a told of its agents (ui.Outcomes). One of the
// one agent name says what the run did where nothing was told of it, and
// where it fell short its reason is the run's own, which its last line says.
// An agent that fell short with no cause known, as where the run's code is
// another program's, has code's kind for its reason, and never none.
func outcomesOf(a asking, name string, code int, run reasons.Token) []ui.Outcome {
	out := slices.Clone(ui.Outcomes)
	switch {
	case name == "":
	case len(out) == 0:
		out = []ui.Outcome{{Name: name, Result: resultFor(a, code, run), Reason: run}}
	case len(out) == 1 && run != "" && ui.Fell(out[0].Result):
		out[0].Reason = run
	}
	for i, o := range out {
		if ui.Fell(o.Result) {
			out[i].Reason = cmp.Or(o.Reason, reasonwords.ForKind(ending.KindOf(code)), reasons.CauseFailed)
		}
	}
	return out
}

// sayAgents prints the run's agentDoc on stdout, where this run answers
// with one, its run token the one reasonLine names.
func sayAgents(code int) {
	if !answering.on {
		return
	}
	run := runToken(code, ui.Ended, ui.Cause, ui.Passed)
	b, err := json.MarshalIndent(agentsOf(ui.Fleet, outcomesOf(answering, cmp.Or(answering.named, ui.Agent), code, run), run, code), "", "  ")
	if err != nil {
		return
	}
	out, _ := cmd.Console().Passthrough()
	_, _ = fmt.Fprintln(out, string(b)) //nolint:errcheck // a stdout that fails has no one to tell
}
