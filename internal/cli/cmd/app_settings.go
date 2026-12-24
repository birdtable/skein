package cmd

// What the app says of a fleet's settings: what its files declare, and each
// warning that skein fleet check prints, whole, the deny rules of one list as one.

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// warnings is the settings of the roster at file with the warnings skein fleet
// check prints, or why they could not be read.
func (s *appSource) warnings(file string) tui.SettingsRead {
	mp, err := machine.ConfigPath(s.d)
	if err != nil {
		return tui.SettingsRead{Why: err.Error()}
	}
	t, err := rostertree.LoadKept(rostertree.Paths{Roster: file, Machine: mp, Dirs: s.d})
	if err != nil {
		return tui.SettingsRead{Why: err.Error()}
	}
	f := t.Formation
	out := settingsOf(append(t.Warnings(), plan.RoomWarnings(t)...), func(name string) string { return settingsPath(name, file, mp) })
	out.Sound = fmt.Sprintf("%s is sound: %s, %s, %s.", filepath.Base(file), plural(len(f.Agents), "agent", "agents"),
		plural(len(f.Teams), "team", "teams"), plural(len(t.Declared()), "kind", "kinds"))
	return out
}

// settingsPath is where the file that a warning calls name is: machine.toml, or a
// file beside the roster. "" where it is not there.
func settingsPath(name, file, machineFile string) string {
	for _, p := range []string{name, filepath.Join(filepath.Dir(file), name), machineFile} {
		if filepath.Base(p) != filepath.Base(name) || !filepath.IsAbs(p) {
			continue
		}
		if _, err := os.Stat(p); err == nil { //nolint:gosec // whether a file the roster or its own check named is there
			return p
		}
	}
	return ""
}

// settingsOf is ws as the app shows them, the deny globs of one list as one,
// each opened at the path that where gives its file.
func settingsOf(ws []roster.Warning, where func(name string) string) tui.SettingsRead {
	var out tui.SettingsRead
	for i := 0; i < len(ws); i++ {
		w := ws[i]
		same := i + 1
		for isDenyGlob(w) && same < len(ws) && isDenyGlob(ws[same]) && ws[same].File == w.File && ws[same].Line == w.Line {
			same++
		}
		path := where(w.File)
		if isDenyGlob(w) {
			out.Warnings = append(out.Warnings, denyWarning(ws[i:same], path))
			i = same - 1
			continue
		}
		says, _, _ := strings.Cut(w.Msg, "\n")
		out.Warnings = append(out.Warnings, tui.Warning{
			Key: w.File + ": " + w.Msg, At: placeOfWarning(w), Says: says,
			Path: path, Line: w.Line, Now: lineAt(path, w.Line), Why: w.Msg,
		})
	}
	return out
}

// placeOfWarning is w's file and line, as skein names them.
func placeOfWarning(w roster.Warning) string {
	if w.Line == 0 {
		return filepath.ToSlash(w.File)
	}
	return fmt.Sprintf("%s:%d", filepath.ToSlash(w.File), w.Line)
}

// denyMark is what parts a deny glob's pattern from what check says of it.
const denyMark = ": " + roster.DenyGlobText + ":\n"

// isDenyGlob is whether w is of a deny glob that reads the whole command line.
func isDenyGlob(w roster.Warning) bool { return strings.Contains(w.Msg, denyMark) }

// denyFixes is how many of the tables to write instead a warning shows.
const denyFixes = 2

// flagIn is a flag in a deny pattern.
var flagIn = regexp.MustCompile(`[ *](--?[A-Za-z][\w-]*)`)

// denyWarning is ws, the deny globs of one list, as one warning.
func denyWarning(ws []roster.Warning, path string) tui.Warning {
	var patterns, fixes []string
	for _, w := range ws {
		pattern, fix, _ := strings.Cut(w.Msg, denyMark)
		patterns = append(patterns, pattern)
		if fix = strings.TrimSpace(fix); !slices.Contains(fixes, fix) {
			fixes = append(fixes, fix)
		}
	}
	out := tui.Warning{
		Key: ws[0].File + ": " + strings.Join(patterns, " "), At: placeOfWarning(ws[0]), Path: path, Line: ws[0].Line,
		Says: "1 deny rule reads the whole command line", Now: fmt.Sprintf("deny = [%q]", patterns[0]), Why: "This rule reads",
	}
	if n := len(ws); n > 1 {
		out.Says = fmt.Sprintf("%d deny rules read the whole command line", n)
		out.Now = fmt.Sprintf("deny = [%q, …]", patterns[0])
		out.Why = fmt.Sprintf("These %d rules read", n)
	}
	flag := "the flag"
	if m := flagIn.FindStringSubmatch(patterns[0]); m != nil {
		flag = m[1]
	}
	out.Why += " the whole command line, so a commit message that mentions " + flag + " is refused too. A [rules] entry matches the flag on each command instead:"
	out.Fix = strings.Join(fixes[:min(len(fixes), denyFixes)], "\n\n")
	if more := len(fixes) - denyFixes; more > 0 {
		out.Fix += fmt.Sprintf("\n\n%d more: %s prints each.", more, names.Tool+" "+names.Check)
	}
	return out
}

// lineAt is line of the file at path as it is written, a secret in it taken out,
// "" where it has none or can't be read.
func lineAt(path string, line int) string {
	raw, err := os.ReadFile(path) //nolint:gosec // a fleet's own settings file, which its check just read
	if err != nil || line < 1 {
		return ""
	}
	lines := strings.Split(string(raw), "\n")
	if line > len(lines) {
		return ""
	}
	return redact.Shapes().String(strings.TrimSpace(lines[line-1]))
}

// Edit is the run that opens path in the person's own editor, which VISUAL or
// else EDITOR names.
func (h appHand) Edit(ctx context.Context, path string, line int) tui.ExecCommand {
	named := cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR"))           //nolint:forbidigo // the person's own choice of editor, which nothing hands the surface
	term := spec.Terminal{In: os.Stdin, Out: os.Stdout, Err: os.Stderr} //nolint:forbidigo // the editor takes over the process's own terminal, which the app has given up
	return editing(func() error { return proc.Edit(ctx, term, named, path, line) })
}

// editing is one visit to the editor, on the process's own streams.
type editing func() error

// Run opens the editor.
func (e editing) Run() error { return e() }

// The streams are the process's own, which the editor reads and writes.
func (e editing) SetStdin(io.Reader)  {}
func (e editing) SetStdout(io.Writer) {}
func (e editing) SetStderr(io.Writer) {}
