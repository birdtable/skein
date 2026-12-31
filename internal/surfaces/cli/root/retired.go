package root

// --apply, refused by name in kernel/retired's words. The commands and flags
// 0.6 renamed are unknown ones, answered as any typo is.

import (
	"bytes"
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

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

// misflagged answers a flag c does not have. A word before it that is no
// command of c's is the mistake, and the flag was for it: skein stop --all is
// an unknown command. --apply on a command that acts is refused by name, since
// every script and card from before 0.7 types it.
func misflagged(c *cobra.Command, err error) error {
	unknown := new(pflag.NotExistError)
	if !errors.As(err, &unknown) {
		return err
	}
	if typed := c.Flags().Args(); len(typed) > 0 && c.HasSubCommands() && c.Args != nil {
		if no := c.Args(c, typed); no != nil {
			return no
		}
	}
	if c.Annotations[annotationActs] == "" || "--"+unknown.GetSpecifiedName() != retired.Apply {
		return err
	}
	return applyGone(c)
}

// applyGone refuses c's line for its --apply, saying what to type.
func applyGone(c *cobra.Command) error {
	n, _ := retired.Find(retired.Flag, retired.Apply)
	return refuseName(n.Line()+". Nothing ran", pathOf(c), asksJSON(c) || ui.Run.JSON)
}

// asksJSON is whether c was given --json.
func asksJSON(c *cobra.Command) bool {
	f := c.Flags().Lookup(flagJSON)
	return f != nil && f.Value.String() == given
}

// oldVariable is the retired variable set here with its new name unset, which
// is refused: skein reads the new name alone, and would act on the folder's
// fleet in place of the one named.
func oldVariable() (retired.Name, bool) {
	for _, n := range retired.All() {
		if n.Kind == retired.Env && os.Getenv(n.Old) != "" && os.Getenv(n.New) == "" { //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
			return n, true
		}
	}
	return retired.Name{}, false
}
