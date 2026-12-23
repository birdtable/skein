package root

// An agent's verb run with --json: what it came to for each agent, as one
// object once the run ends, a dry run's too.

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

// agentVerbs are the commands that act on agents, by path, whose --json answers what
// came of each.
func agentVerbs() []string {
	return []string{names.Up, names.Start, names.Run, names.Stop, names.Down, names.Park, names.Send, names.Diff}
}

// changeVerbs are the commands that change one agent's place in the fleet, by
// path, each with the result of one that did: their --json is runDoc, with that
// agent's line in it.
func changeVerbs() map[string]string {
	return map[string]string{
		names.Add: ui.ResultAdded, names.Adopt: ui.ResultImported, names.Remove: ui.ResultRemoved,
		names.Rename: ui.ResultRenamed, names.Assign: ui.ResultAssigned,
	}
}

// changedBy is the one agent c, one of changeVerbs, changes when run with
// args: the first it names, a rename's by its old name, and an import's by the
// name it gives. "" for any other command.
func changedBy(c *cobra.Command, args []string) string {
	verb := pathOf(c)
	switch {
	case changeVerbs()[verb] == "" || len(args) == 0:
		return ""
	case verb == names.Adopt:
		return c.Flag("as").Value.String()
	}
	return args[0]
}

// An asking is a run that answers once it ends (on), an agent's verb with
// agentDoc and any other (lines) with runDoc: the command it ran, whether
// dry, the one agent it named, "" for a run of the fleet or of no agent, and
// what runDoc says it changed and said.
type asking struct {
	on, dry, lines bool
	verb, named    string
	changed, said  []string
}

var answering asking //nolint:gochecknoglobals // one run's, as ui.Ended is

// wireAgentJSON gives each agent's verb under root its --json, where it has
// none, and the answer of a run with it.
func wireAgentJSON(root *cobra.Command) {
	for _, verb := range agentVerbs() {
		if c, _, err := root.Find(names.Argv(verb)); err == nil && c.RunE != nil {
			agentJSON(c)
		}
	}
}

// agentJSON wraps c's run: with --json the person's lines go to stderr, the
// command runs as it does without --json, and the run's end prints agentDoc
// on stdout (sayAnswer).
func agentJSON(c *cobra.Command) {
	c.Flags().Bool("json", false, "Emit what came of each agent in the machine-readable form, once the run ends")
	answersJSON(c)
	run := c.RunE
	c.RunE = func(c *cobra.Command, args []string) error {
		if !is(c, "json") {
			return run(c, args)
		}
		answering = asking{on: true, dry: is(c, flagDryRun), verb: pathOf(c), named: namedBy(c, args)}
		var err error
		_, errOut := cmd.Console().Passthrough()
		cmd.Console().Capture(errOut, func() { err = run(c, args) })
		return err
	}
}

// misread is the answer of a line the command tree refused, a flag it does
// not have or an argument too few, whose command so never ran: one that asks
// for --json before any --, of a command answered once its run ends, still
// gets its object, which names no agent and no change. The zero asking for
// any other line.
func misread(root *cobra.Command, args []string) asking {
	c, rest, err := root.Find(args)
	if err != nil || c.Annotations[annotationAnswers] == "" {
		return asking{}
	}
	if i := slices.Index(rest, "--"); i >= 0 {
		rest = rest[:i]
	}
	if !slices.Contains(rest, dashJSON) && !slices.Contains(rest, dashJSON+"=true") {
		return asking{}
	}
	return asking{on: true, verb: pathOf(c), lines: !slices.Contains(agentVerbs(), pathOf(c))}
}

// namedBy is the one agent c's run with args is of, and "" for none: run
// names a kind, and a send that takes back notes sends nothing. Whether the
// second word of a send is its text or another agent only the roster says, so
// the send tells the one agent it is of itself (ui.Agent).
func namedBy(c *cobra.Command, args []string) string {
	if len(args) != 1 || pathOf(c) == names.Run {
		return ""
	}
	if c.Flags().Changed("withdraw") || c.Flags().Changed("held") && is(c, flagDryRun) {
		return ""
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
// its last line on stderr names), its ending, word and code, and the plan or
// the diff behind it where the command has one.
type agentDoc struct {
	Fleet  string      `json:"fleet"`
	Agents []agentLine `json:"agents"`
	Reason *string     `json:"reason"`
	Retry  *string     `json:"retry"`
	Ending ending.Told `json:"ending"`
	ui.Detail
}

// agentsOf is the answer of a run that exited code, with outcomes told of
// fleet and the run's token, "" for none.
func agentsOf(fleet string, outcomes []ui.Outcome, run reasons.Token, code int) agentDoc {
	d := agentDoc{Fleet: fleet, Agents: agentLines(outcomes), Ending: ending.Tell(code)}
	if with := ui.Detailed.Load(); with != nil {
		d.Detail = *with
	}
	d.Reason, d.Retry = said(run)
	return d
}

// agentLines are outcomes as an answer lists them, [] for none.
func agentLines(outcomes []ui.Outcome) []agentLine {
	lines := make([]agentLine, 0, len(outcomes))
	for _, o := range outcomes {
		l := agentLine{Name: o.Name, Result: o.Result}
		l.Reason, l.Retry = said(o.Reason)
		lines = append(lines, l)
	}
	return lines
}

// resultFor is what the run a for one agent came to, where the command told
// none itself: by whether it exited 0, and a start the run's token says
// queued.
func resultFor(a asking, code int, run reasons.Token) string {
	ok := code == 0
	if ok && a.dry && run == "" {
		return ui.ResultPlanned
	}
	if did := changeVerbs()[a.verb]; ok && did != "" {
		return did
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
	case names.Send:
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
	out := ui.Outcomes()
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

// sayAnswer prints the run's agentDoc or runDoc on stdout, where this run
// answers with one, its run token the one reasonLine names.
func sayAnswer(code int) {
	if !answering.on {
		return
	}
	run := runToken(code, ui.Ended.Load(), ui.Cause.Load(), ui.Passed.Load())
	var doc any = runOf(answering, ui.Fleet.Load(), run, code)
	if !answering.lines {
		doc = agentsOf(ui.Fleet.Load(), outcomesOf(answering, cmp.Or(answering.named, ui.Agent.Load()), code, run), run, code)
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return
	}
	out, _ := cmd.Console().Passthrough()
	_, _ = fmt.Fprintln(out, string(b)) //nolint:errcheck // a stdout that fails has no one to tell
}
