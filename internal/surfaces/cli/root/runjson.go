package root

// The --json of a command with none of its own: the run as one object, for
// the commands that change something no agent's result says, and those that
// answer in lines.

import (
	"bytes"
	"io"
	"slices"
	"strings"

	look "github.com/birdtable/go-console/ui"
	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// annotationAnswers marks a command whose --json is answered once its run
// ends (answering), and not by the command itself.
const annotationAnswers = "skein.json.answers"

// noAnswer are the commands that take no --json, by path under the root, and
// why.
func noAnswer() map[string]string {
	return map[string]string{
		names.Hook:             "its stdout is the runtime's",
		names.Hook + " claude": "its stdout is the runtime's",
	}
}

// wireRunJSON gives every command under root that has no --json its one, but
// for noAnswer's, the shell's completion and a command whose flags are
// another program's.
func wireRunJSON(root *cobra.Command) {
	var walk func(c *cobra.Command, path string)
	walk = func(c *cobra.Command, path string) {
		for _, sub := range c.Commands() {
			walk(sub, strings.TrimSpace(path+" "+sub.Name()))
		}
		if _, none := noAnswer()[path]; none || path == "" || c.RunE == nil || c.DisableFlagParsing || c.Flags().Lookup("json") != nil {
			return
		}
		runJSON(c)
	}
	walk(root, "")
}

// runJSON wraps c's run: with --json the person's lines go to stderr, and the
// run's end prints them on stdout in runDoc (sayAnswer).
func runJSON(c *cobra.Command) {
	c.Flags().Bool("json", false, "Emit what the run said and changed in the machine-readable form, once it ends")
	answersJSON(c)
	run := c.RunE
	c.RunE = func(c *cobra.Command, args []string) error {
		if !is(c, "json") {
			return run(c, args)
		}
		answering = asking{on: true, dry: is(c, flagDryRun), verb: pathOf(c), lines: true, named: changedBy(c, args)}
		var said bytes.Buffer
		var err error
		_, errOut := cmd.Console().Passthrough()
		cmd.Console().Capture(io.MultiWriter(errOut, &said), func() {
			err = run(c, args)
			if answering.changed == nil { // a quiet run kept its own (quietly)
				answering.changed = cmd.Console().Changes()
			}
		})
		// one that acts and stopped before it did, at its question, changed nothing
		answering.dry = answering.dry || c.Annotations[annotationActs] != "" && cmd.Console().DryRun()
		answering.said = linesOf(said.String())
		return err
	}
}

// answersJSON marks c with annotationAnswers.
func answersJSON(c *cobra.Command) {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[annotationAnswers] = given
}

// linesOf is text's lines as a program reads them: no escape, no indent and
// no blank one.
func linesOf(text string) []string {
	lines := strings.Split(look.Strip(text), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return slices.DeleteFunc(lines, func(l string) bool { return l == "" })
}

// runDoc is the --json answer of a command with none of its own: the fleet,
// "" where the command read no roster, the agent it is of as agentDoc lists
// one, left out where the command changes none (changeVerbs), each change it made or, in a dry run,
// would make, the lines a person is told on stdout, the closing words among
// them, the error it ended on where it said one, null where it did not, and the run's reason, retry and ending as agentDoc has them.
type runDoc struct {
	Fleet   string      `json:"fleet"`
	Agents  []agentLine `json:"agents,omitzero"`
	DryRun  bool        `json:"dry_run"`
	Changes []string    `json:"changes"`
	Lines   []string    `json:"lines"`
	Error   *string     `json:"error"`
	Reason  *string     `json:"reason"`
	Retry   *string     `json:"retry"`
	Ending  ending.Told `json:"ending"`
}

// runOf is the answer of the run a of fleet that exited code, run its token.
func runOf(a asking, fleet string, run reasons.Token, code int) runDoc {
	d := runDoc{Fleet: fleet, DryRun: a.dry, Changes: append([]string{}, a.changed...), Lines: append([]string{}, a.said...), Ending: ending.Tell(code)}
	if changeVerbs()[a.verb] != "" {
		d.Agents = agentLines(outcomesOf(a, a.named, code, run))
	}
	if e := ui.Died.Load(); e != nil {
		said := e.What()
		d.Error = &said
	}
	d.Reason, d.Retry = said(run)
	return d
}
