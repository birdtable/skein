// Package cmd is one file per command, each returning an exit code.
package cmd

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// printJSON prints v as a --json report, indented.
func printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return ui.Die("could not render the report: %v", err)
	}
	fmt.Println(string(b))
	return 0
}

// Typed is the command line that does what was asked, as it was typed: every
// flag it was given, --file too, but --dry-run and a program's --json. The
// root sets it before each command that acts.
var Typed string

// typedLine is Typed, or fallback for a caller that came in without the
// root, as the tests do.
func typedLine(fallback string) string { return cmp.Or(Typed, fallback) }

// dryRan ends a dry run: what is what it left undone, and on what account
// where the run itself would not have done it.
func dryRan(what string) int {
	if asking != nil {
		asking.left = what
		return 0
	}
	return ui.End(ui.Done("dry run, " + what))
}

// NotBuilt is every command this build declares and does not do. It
// refuses, changes nothing, and says it is not built.
func NotBuilt(command string) int {
	return ui.End(ui.Refused(fmt.Sprintf("%s %s is not built", names.Tool, command)))
}

// load reads the formation file under d, or says what is wrong with it, every line,
// and ends not ready (4): there is no roster to run on until it loads.
func load(d paths.Dirs, path string) (*roster.Formation, int) {
	f, err := rostertree.LoadRoster(d, path)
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
	var nr *rostertree.NoRosterError
	if !errors.As(err, &nr) {
		return msg
	}
	for _, v := range fleetVars() {
		if v.value != "" {
			msg += "\n" + v.name + "=" + v.value + " is not a registered fleet"
		}
	}
	entries, rerr := registry.Read(d)
	switch {
	case rerr != nil:
		return msg + "\nthe fleets skein knows could not be read: " + rerr.Error()
	case len(entries) == 0:
		return msg + "\nskein knows no fleet yet: skein fleet init makes one"
	}
	var b strings.Builder
	b.WriteString(msg + "\nname one of the fleets skein knows:")
	for _, e := range entries {
		with, bare := ranLine(os.Args[1:], e.Name)
		fmt.Fprintf(&b, "\n  %s %s\n  SKEIN_FLEET=%s %s %s", names.Tool, with, e.Name, names.Tool, bare)
	}
	return b.String()
}

// ranLine is the command the person typed, once with --fleet name added
// and once as typed for SKEIN_FLEET to go before: their agent, their
// flags, so each line runs as printed. Typed with nothing, it is
// fleet show. --fleet goes before a "--", where a flag still is one. A line no
// shell can carry is said in words (pasteLine).
func ranLine(args []string, fleet string) (with, bare string) {
	if len(args) == 0 {
		args = names.Argv(names.Overview)
	}
	at := slices.Index(args, "--")
	if at < 0 {
		at = len(args)
	}
	named := slices.Concat(args[:at], []string{"--fleet", fleet}, args[at:])
	return pasteLine("(your command with --fleet "+fleet+"; no line to paste)", named), pasteLine("(your command)", args)
}
