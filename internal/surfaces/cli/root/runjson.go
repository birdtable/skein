package root

// The --json of a command with none of its own: the run as one object, for
// the commands that change something no agent's result says, and those that
// answer in lines.

import (
	"bytes"
	"errors"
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

// annotationOwnJSON marks a command that prints its --json itself.
const annotationOwnJSON = "skein.json.own"

// ownJSON has c print its --json itself: each run finds in to whether it was
// asked for. c's run is set before.
func ownJSON(c *cobra.Command, to *bool) {
	marked(c, annotationOwnJSON)
	run := c.RunE
	c.RunE = func(c *cobra.Command, args []string) error {
		*to = is(c, flagJSON)
		return run(c, args)
	}
}

// hasJSON is whether c answers --json, itself or once its run ends.
func hasJSON(c *cobra.Command) bool {
	return c.Annotations[annotationOwnJSON] != "" || c.Annotations[annotationAnswers] != ""
}

// The commands cobra adds by itself.
const (
	nameCompletion = "completion"
	nameHelp       = "help"
)

// noAnswer are the commands that refuse --json, by path under the root, and
// why. A command under one of them refuses it too, on the same words.
func noAnswer() map[string]string {
	return map[string]string{
		"":             "it opens the app or prints the help; " + names.Tool + " " + names.Agent + " --json is every agent's state",
		names.Hook:     "its stdout is the runtime's",
		names.CI:       "it only lists what is under it",
		names.Log:      "it only lists what is under it",
		nameCompletion: "it prints a shell's script",
		nameHelp:       "it prints a page for a person",
	}
}

// refuseJSON is the refusal of a --json given to c, nil where c answers one.
func refuseJSON(c *cobra.Command) error {
	if hasJSON(c) {
		return nil
	}
	path := pathOf(c)
	why, ok := noAnswer()[path]
	if noun, _, under := strings.Cut(path, " "); !ok && under {
		why, ok = noAnswer()[noun]
	}
	if !ok {
		return errors.New(c.CommandPath() + " has no --json")
	}
	return errors.New(c.CommandPath() + " has no --json: " + why)
}

// refuseGroupJSON has the command args name refuse --json where it runs
// nothing: cobra prints the help of such a one before any check of its flags.
func refuseGroupJSON(tree *cobra.Command, args []string) {
	c, _, err := tree.Find(args)
	if err != nil || c.Runnable() {
		return
	}
	c.PersistentPreRunE = func(*cobra.Command, []string) error { return nil }
	c.RunE = func(c *cobra.Command, _ []string) error { return refuseJSON(c) }
}

// wireRunJSON gives every command under root with no answer to --json its
// one, but for noAnswer's and a command whose flags are another program's.
func wireRunJSON(root *cobra.Command) {
	var walk func(c *cobra.Command, path string)
	walk = func(c *cobra.Command, path string) {
		for _, sub := range c.Commands() {
			walk(sub, strings.TrimSpace(path+" "+sub.Name()))
		}
		noun, _, _ := strings.Cut(path, " ")
		if _, none := noAnswer()[path]; none || noun == names.Hook || c.RunE == nil || c.DisableFlagParsing || hasJSON(c) {
			return
		}
		runJSON(c)
	}
	walk(root, "")
}

// runJSON wraps c's run: with --json the person's lines go to stderr, and the
// run's end prints them on stdout in runDoc (sayAnswer).
func runJSON(c *cobra.Command) {
	answersJSON(c)
	run := c.RunE
	c.RunE = func(c *cobra.Command, args []string) error {
		if !is(c, flagJSON) {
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
