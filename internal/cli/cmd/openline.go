package cmd

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/go-console/ui"
	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// hereDialect is the shell the person runs skein from, as go-console reads
// it from the processes above this one; a test hands its own.
var hereDialect = ui.HereDialect //nolint:gochecknoglobals // a test's seam: the real one reads the process table

// openLine is c as the person's own shell runs it: the runtime's line where
// that shell is a POSIX one or can't be told, and otherwise lineFor's.
func openLine(c spec.Command) string {
	d, err := hereDialect()
	if err != nil {
		d = shell.POSIX
	}
	return lineFor(d, c, spec.Wired.Runtime("").Open.Line)
}

// lineFor is c as a line for a shell of dialect d, posix being the
// runtime's own line for a POSIX shell, which sets c's environment through
// env. A POSIX shell on a system of drives gets that same argv in go-shell's
// MSYS dialect, which keeps its runtime from rewriting a word. Any other
// shell has no env and reads quotes its own way, so the argv is quoted by
// go-shell for it, and a variable c needs is said in words before the
// line, never spelled in a syntax one of those shells would misread. A line for
// cmd may start with a double quote: it is pasted at cmd's prompt, which keeps
// it, and is no argument of cmd /c, which would take it off. An
// argv go-shell refuses for the shell is said in words, as posix says its
// own.
func lineFor(d shell.Dialect, c spec.Command, posix func(spec.Command) string) string {
	if d == shell.POSIX {
		return posix(c)
	}
	argv, set := c.Argv, ""
	keys := slices.Sorted(maps.Keys(c.Env))
	if d == shell.MSYS && len(keys) > 0 {
		pre := []string{"env"}
		for _, k := range keys {
			pre = append(pre, k+"="+c.Env[k])
		}
		argv, keys = append(pre, argv...), nil
	}
	for _, k := range keys {
		set += fmt.Sprintf("set %s to %s in your shell, then run: ", k, c.Env[k])
	}
	line, err := shell.Quote(d, argv)
	if err != nil {
		return strings.TrimSuffix(set, "run: ") + fmt.Sprintf("no line to paste (%v): run %q by hand", err, argv)
	}
	return set + line
}
