// Package cmd is one file per command, each returning an exit code.
package cmd

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// printJSON prints v as a --json report, indented, with the run's ending where code is given.
func printJSON(v any, code ...int) int {
	b, err := ending.JSON(v, code...)
	if err != nil {
		return ui.Die("could not render the report: %v", err)
	}
	fmt.Println(string(b))
	return 0
}

// Typed is the command line that does what this dry run shows: the line as
// it was typed, every flag it was given, --file too, ending on --apply. The
// root sets it before each command that takes --apply.
var Typed string

// Offered is whether this run's dry run ended on its --apply line, which
// the root offers to run at a terminal instead of having it retyped.
var Offered bool

// applyLine is the line a dry run ends on: Typed, or fallback for a caller
// that came in without the root, as the tests do.
func applyLine(fallback string) string {
	Offered = true
	if Typed != "" {
		return Typed
	}
	return fallback
}

// NotBuilt is every command this build declares and does not do. It
// refuses, changes nothing, and says it is not built.
func NotBuilt(command string) int {
	return ui.End(ui.Refused(fmt.Sprintf("%s %s is not built", names.Tool, command)))
}

// load reads the formation file under d, or says what is wrong with it, every line,
// and ends not ready (4): there is no roster to run on until it loads.
func load(d paths.Dirs, path string) (*formation.Formation, int) {
	f, err := formation.Load(d, path)
	if err != nil {
		return nil, ending.As(ending.NotReady, ui.Die("%s", loadMessage(d, err)))
	}
	return f, 0
}

// loadMessage is err as a person is told it. A roster that is not there
// also lists the fleets skein knows, from its registry, each with the lines
// that name it from where skein runs.
func loadMessage(d paths.Dirs, err error) string {
	msg := err.Error()
	var nr *formation.NoRosterError
	if !errors.As(err, &nr) {
		return msg
	}
	if p := os.Getenv("SKEIN_PROJECT"); p != "" {
		msg += "\nSKEIN_PROJECT=" + p + " is not a registered project"
	}
	entries, rerr := registry.Read(d)
	switch {
	case rerr != nil:
		return msg + "\nthe fleets skein knows could not be read: " + rerr.Error()
	case len(entries) == 0:
		return msg + "\nskein knows no fleet yet: skein init makes one"
	}
	var b strings.Builder
	b.WriteString(msg + "\nname one of the fleets skein knows:")
	for _, e := range entries {
		with, bare := ranLine(os.Args[1:], e.Name)
		fmt.Fprintf(&b, "\n  %s %s\n  SKEIN_PROJECT=%s %s %s", names.Tool, with, e.Name, names.Tool, bare)
	}
	return b.String()
}

// ranLine is the command the person typed, once with --project name added
// and once as typed for SKEIN_PROJECT to go before: their agent, their
// flags, so each line runs as printed. Typed with nothing, it is
// status. --project goes before a "--", where a flag still is one. A line no
// shell can carry is said in words (pasteLine).
func ranLine(args []string, project string) (with, bare string) {
	if len(args) == 0 {
		args = []string{"status"}
	}
	at := slices.Index(args, "--")
	if at < 0 {
		at = len(args)
	}
	named := slices.Concat(args[:at], []string{"--project", project}, args[at:])
	return pasteLine("(your command with --project "+project+"; no line to paste)", named), pasteLine("(your command)", args)
}
