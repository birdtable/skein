package root

// The names 0.6 retires, refused: each is a hidden command, or a hidden flag,
// that does nothing and names what replaced it, in kernel/retired's words.

import (
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// addRetired gives root a hidden command for each retired one, which refuses
// it. One whose first word is a noun of today's (team <team>) is refused by
// the noun (verbOf).
func addRetired(root *cobra.Command) {
	for _, r := range retired.All() {
		if r.Kind != retired.Command {
			continue
		}
		at := root
		for w := range strings.FieldsSeq(r.Old) {
			if strings.HasPrefix(w, "<") || strings.HasPrefix(w, "-") {
				break
			}
			i := slices.IndexFunc(at.Commands(), func(c *cobra.Command) bool { return c.Name() == w })
			if i < 0 {
				at.AddCommand(retiredCmd(w))
				break // its other words are its arguments
			}
			if at = at.Commands()[i]; at.DisableFlagParsing {
				break
			}
		}
	}
}

// retiredCmd is the retired command word, which takes any line and runs
// nothing: no roster is read for it, and no flag of it is an unknown one.
func retiredCmd(word string) *cobra.Command {
	return &cobra.Command{
		Use:                word,
		Hidden:             true,
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		PersistentPreRunE:  func(*cobra.Command, []string) error { return nil },
		RunE: func(c *cobra.Command, args []string) error {
			return refuseRetired(append(names.Argv(pathOf(c)), args...))
		},
	}
}

// refuseRetired refuses the line words, what was typed after skein, naming
// what replaced it. A retired command whose one row needs more words than
// were typed is unknown, as any other word is.
func refuseRetired(words []string) error {
	if i := slices.Index(words, "--"); i >= 0 {
		words = words[:i]
	}
	n, ok := retired.TypedFlag(words)
	if !ok {
		n, ok = retired.Typed(words)
	}
	if !ok {
		return unknownCommand(newRoot("", ""), words)
	}
	return refuseName(n.Line(), words[0], slices.Contains(words, dashJSON) || slices.Contains(words, dashJSON+"=true"))
}

// refuseName ends the run of verb on line, a retired name's: exit 2, with the
// reason renamed. One that asked for --json gets its object alone on stdout, the line
// among its lines, and the line goes to stderr too.
func refuseName(line, verb string, asJSON bool) error {
	say := func() error {
		return exitErr(ending.As(ending.Usage, ui.End(ui.Refused(line).Because(reasons.CauseRenamed))))
	}
	if !asJSON {
		return say()
	}
	answering = asking{on: true, verb: verb, lines: true}
	var said bytes.Buffer
	var err error
	_, errOut := cmd.Console().Passthrough()
	cmd.Console().Capture(io.MultiWriter(errOut, &said), func() { err = say() })
	answering.said = linesOf(said.String())
	return err
}

// given is a flag given, as its value says it, and rosterName the file a roster
// is in.
const (
	given      = "true"
	rosterName = "skein.toml"
)

// misflagged answers a flag c does not have. --apply on a command that acts is
// refused by name, since every script and card from before 0.7 types it.
func misflagged(c *cobra.Command, err error) error {
	unknown := new(pflag.NotExistError)
	if c.Annotations[annotationActs] == "" || !errors.As(err, &unknown) || "--"+unknown.GetSpecifiedName() != retired.Apply {
		return err
	}
	n, _ := retired.Find(retired.Flag, retired.Apply)
	return refuseName(n.Line()+". Nothing ran", pathOf(c), asksJSON(c) || ui.Run.JSON)
}

// flagParkFirst is the old name of engine stop's --pause-first, a hidden flag
// kept so it is refused by its new name and not as an unknown one.
const flagParkFirst = "park-first"

// asksJSON is whether c was given --json.
func asksJSON(c *cobra.Command) bool {
	f := c.Flags().Lookup(flagJSON)
	return f != nil && f.Value.String() == given
}

// refuseFlags refuses a retired flag c was given.
func refuseFlags(c *cobra.Command) error {
	old := ""
	switch {
	case c.Flags().Changed(flagProject) && pathOf(c) == names.Init:
		old = "init --project"
	case c.Flags().Changed(flagProject):
		old = "--project"
	case c.Flags().Changed(flagParkFirst):
		old = "engine stop --park-first"
	}
	if n, ok := retired.Find(retired.Flag, old); ok {
		return refuseName(n.Line(), pathOf(c), asksJSON(c))
	}
	return nil
}

// personsProject is whether SKEIN_PROJECT names the fleet here, set by a
// person, which is refused: in no agent's session, and with no SKEIN_FLEET to
// win over it. A session skein started before 0.6 carries it with its
// SKEIN_AGENT, and it is read there for this release.
func personsProject() bool {
	return os.Getenv("SKEIN_PROJECT") != "" && os.Getenv("SKEIN_FLEET") == "" && os.Getenv("SKEIN_AGENT") == "" //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
}
