package root

// The flags every command takes: what each is, and what it does to a run.

import (
	"bytes"
	"errors"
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
	flagDryRun  = "dry-run"
	flagQuiet   = "quiet"
	flagPlain   = "plain"
	flagNoColor = "no-color"
	flagNoInput = "no-input"
	flagDebug   = "debug"
	flagVersion = "version"
	dashJSON    = "--json" // as typed: a command's own flag, or the one runJSON gives it
)

// globalFlags gives root the flags every command takes, but for --help.
func globalFlags(root *cobra.Command) {
	f := root.PersistentFlags()
	f.String("file", "skein.toml", "The formation file (env: SKEIN_FILE)")
	f.String("project", "", "A registered project, wherever this runs (env: SKEIN_PROJECT)")
	f.String(flagFleet, "", "A registered fleet, wherever this runs (env: SKEIN_FLEET)")
	f.BoolP(flagDryRun, "n", false, "Say what would happen, and change nothing")
	f.BoolP(flagQuiet, "q", false, "Leave out the lines on the way: an --apply that did it all says how it ended")
	f.Bool(flagPlain, false, "Print as into a pipe: no color, no lines fitted to the terminal")
	f.Bool(flagNoColor, false, "Print no color (env: NO_COLOR)")
	f.Bool(flagNoInput, false, "Ask nothing")
	f.Bool(flagDebug, false, "Say on stderr how long each read and call took")
	f.Bool(flagVersion, false, "Print this build, and run nothing")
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
	ui.Run.Quiet, ui.Run.NoInput, ui.Run.DryRun = is(c, flagQuiet), is(c, flagNoInput) || is(c, "json"), is(c, flagDryRun)
	switch {
	case is(c, "json") && is(c, flagPlain):
		return errors.New("--json is a program's form and --plain a person's: give one of them")
	case is(c, flagDryRun) && is(c, "apply"):
		return errors.New("--dry-run changes nothing and --apply does it: give one of them")
	case is(c, flagDryRun) && c.Name() == names.Job && len(args) > 0:
		return errors.New("a job has no dry run: skein job runs its command. Leave --dry-run out")
	}
	return nil
}

// fleetNamed is the registered fleet c's line names, by --fleet or by
// --project, "" for none. A command whose own flag of either name means
// something else (init's --project) names none by it.
func fleetNamed(c *cobra.Command) (string, error) {
	global := func(name string) string {
		if f := c.Flags().Lookup(name); f != nil && f == c.Root().PersistentFlags().Lookup(name) {
			return f.Value.String()
		}
		return ""
	}
	fleet, project := global(flagFleet), global("project")
	if fleet != "" && project != "" && fleet != project {
		return "", errors.New("--fleet " + fleet + " and --project " + project + " name two fleets: give one of them")
	}
	if fleet != "" {
		return fleet, nil
	}
	return project, nil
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
