package root

// The flags every command takes: what each is, and what it does to a run.

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	look "github.com/birdtable/go-console/ui"
	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// The global flags' names, where more than one place reads one.
const (
	flagFleet   = "fleet"
	flagProject = "project" // --fleet's name before 0.6: hidden, and refused
	flagDryRun  = "dry-run"
	flagQuiet   = "quiet"
	flagPlain   = "plain"
	flagNoColor = "no-color"
	flagNoInput = "no-input"
	flagYes     = "yes"
	flagDebug   = "debug"
	flagVersion = "version"
	flagJSON    = "json"
	dashJSON    = "--" + flagJSON // as typed
)

// globalFlags gives root the flags every command takes, but for --help.
func globalFlags(root *cobra.Command) {
	f := root.PersistentFlags()
	f.String("file", rosterName, "The fleet's skein.toml (env: SKEIN_FILE)")
	f.String(flagFleet, "", "A registered fleet, wherever this runs (env: SKEIN_FLEET)")
	f.BoolP(flagDryRun, "n", false, "Say what would happen, and change nothing")
	f.BoolP(flagQuiet, "q", false, "Leave out the lines on the way: a run that did it all says how it ended")
	f.Bool(flagJSON, false, "Answer in the machine-readable form")
	f.Bool(flagPlain, false, "Print as into a pipe: no color, no lines fitted to the terminal")
	f.Bool(flagNoColor, false, "Print no color (env: NO_COLOR)")
	f.Bool(flagNoInput, false, "Ask nothing")
	f.BoolP(flagYes, "y", false, "Answer yes in advance, where the command asks before it acts")
	f.Bool(flagDebug, false, "Say on stderr how long each read and call took")
	f.Bool(flagVersion, false, "Print this build, and run nothing")
	f.String(flagProject, "", "Now --"+flagFleet)
	_ = f.MarkHidden(flagProject) //nolint:errcheck // it is defined on the line above
}

// early are the global flags that act before the tree reads the line: on the
// session every command prints through, on the banner and on the trace.
type early struct{ quiet, plain, noColour, debug, version, json bool }

// readEarly is early as args give it, up to any --. A line whose flags are
// another program's (the hook's, the forge program's) gives none.
func readEarly(args []string) early {
	var e early
	if len(args) > 0 && (args[0] == names.Hook || args[0] == names.Forge) {
		return e
	}
	if i := slices.Index(args, "--"); i >= 0 {
		args = args[:i]
	}
	for _, a := range args {
		name, value, given := strings.Cut(a, "=")
		on, err := strconv.ParseBool(value)
		on = on && err == nil || !given
		switch name {
		case "--" + flagQuiet, "-q":
			e.quiet = on
		case "--" + flagPlain:
			e.plain = on
		case "--" + flagNoColor:
			e.noColour = on
		case "--" + flagDebug:
			e.debug = on
		case "--" + flagVersion:
			e.version = on
		case dashJSON:
			e.json = on
		}
	}
	return e
}

// on is t as e has the run print on it: under --plain it is what a pipe is,
// but for its keys, so a question is still asked. Under --json it is a pipe
// too, whose lines the answer holds as they were said.
func (e early) on(t look.Terminal) look.Terminal {
	if e.plain || e.json || e.noColour {
		t.Colour, t.ErrColour, t.ColourBits = false, false, 0
	}
	if e.plain || e.json {
		t.Width, t.Height, t.Unicode = 0, 0, false
	}
	return t
}

// versionArgs is the line of a run with --version: version's, in its --json
// form where that was asked for.
func (e early) versionArgs() []string {
	if e.json {
		return []string{names.Version, dashJSON}
	}
	return []string{names.Version}
}

// is is whether c's global bool flag name is on.
func is(c *cobra.Command, name string) bool {
	on, err := c.Flags().GetBool(name)
	return err == nil && on
}

// checkGlobals refuses the global flags c was given that say two things, and
// keeps the ones a command reads as it runs (ui.Run). A program that asks for
// --json is asked nothing.
func checkGlobals(c *cobra.Command, args []string) error {
	ui.Run.Quiet, ui.Run.JSON, ui.Run.DryRun = is(c, flagQuiet), is(c, flagJSON), is(c, flagDryRun)
	ui.Run.NoInput = is(c, flagNoInput) || ui.Run.JSON
	if is(c, flagJSON) {
		if err := refuseJSON(c); err != nil {
			return err
		}
	}
	switch {
	case is(c, flagJSON) && is(c, flagPlain):
		return errors.New("--json is a program's form and --plain a person's: give one of them")
	case is(c, flagDryRun) && is(c, flagApply):
		return errors.New("--dry-run changes nothing and --apply does it: give one of them")
	case is(c, flagDryRun) && is(c, flagYes):
		return errors.New("--dry-run changes nothing and --yes does it: give one of them")
	case c.Flags().Changed(flagApply) && !is(c, flagApply):
		return errors.New("--apply=false is no dry run: --dry-run says what the command would do, and changes nothing")
	case unsaid(c):
		return errors.New("an agent's " + c.CommandPath() + " needs --apply to act or --dry-run to preview, until v0.7. Nothing ran")
	case is(c, flagDryRun) && pathOf(c) == names.Job && len(args) > 0:
		return errors.New("a job has no dry run: skein job runs its command. Leave --dry-run out")
	}
	return nil
}

// unsaid is whether c acts and an agent runs it without saying which it
// means, --apply or --dry-run. A bare verb was the preview until 0.6, so an
// agent whose card still says that would act without meaning to, and a
// roster's deny rule on a verb with --apply would not see it act.
func unsaid(c *cobra.Command) bool {
	return c.Flags().Lookup(flagApply) != nil && !is(c, flagApply) && !is(c, flagDryRun) && byAgent()
}

// byAgent is whether an agent's session runs this.
func byAgent() bool { return os.Getenv("SKEIN_AGENT") != "" } //nolint:forbidigo // cli.config.3: nothing hands the surface its environment

// fleetNamed is the registered fleet c's line names by --fleet, "" for none.
func fleetNamed(c *cobra.Command) string {
	if f := c.Flags().Lookup(flagFleet); f != nil {
		return f.Value.String()
	}
	return ""
}

// quietly is run, an applied one's where applied. Under --quiet its lines are
// held back: one that did it all (0) says its closing words alone, and one
// that fell short, or closed on no words, says every line, so nothing that
// says why is lost. Holding the lines back takes their changes off the
// session, so they are kept for a --json answer first.
func quietly(applied bool, run func() error) error {
	if !applied || !ui.Run.Quiet {
		return run()
	}
	var held bytes.Buffer
	var err error
	cmd.Console().Capture(&held, func() {
		err = run()
		answering.changed = cmd.Console().Changes()
	})
	if e := ui.Ended.Load(); err == nil && e != nil {
		e.Print()
		return nil
	}
	out, _ := cmd.Console().Passthrough()
	_, _ = out.Write(held.Bytes()) //nolint:errcheck // a stdout that fails has no one to tell
	return err
}
