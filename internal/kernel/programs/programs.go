// Package programs is the one place that knows skein's programs: what each
// is called, as it is typed and as a person is shown it, and how one finds
// another of its own release. packaging/nameplate.json says the same names
// to what packs a release, and a test holds the two equal.
package programs

import (
	"os"
	"path/filepath"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Skein is the program a person types.
func Skein() Part { return Part{Name: names.Tool, Title: "Skein", Identifier: "dev.skein"} }

// Engine is the Engine's program.
func Engine() Part {
	return Part{Name: spec.EngineProgram, Title: spec.EngineTitle, Identifier: "dev.skein.engine"}
}

// Database is the program that holds the databases.
func Database() Part {
	return Part{Name: spec.DatabaseProgram, Title: spec.DatabaseTitle, Identifier: "dev.skein.database"}
}

// Hook is the small hook program, which an agent's session runs.
func Hook() Part {
	return Part{Name: spec.HookProgram, Title: spec.HookTitle, Identifier: "dev.skein.hook"}
}

// All is every program a release shows a person, the main one first.
func All() []Part { return []Part{Skein(), Engine(), Database(), Hook()} }

// HookOf is the small hook program in the release of skein, by the path it
// is typed by, where runs says it runs, and "" where there is none to use. One
// that would hand what it can't answer to another skein than this is none: a
// build under a name of its own beside an installed skein has that one's.
func HookOf(skein string, runs func(path string) bool) string {
	if runs == nil {
		return ""
	}
	hook := Beside(skein, Hook())
	if !runs(hook) {
		return ""
	}
	mine, err := os.Stat(skein)
	if err != nil {
		return ""
	}
	if its, err := os.Stat(Beside(hook, Skein())); err != nil || !os.SameFile(mine, its) {
		return ""
	}
	return Typed(hook, Hook())
}

// Beside is where p is in the release that from is a program of. Where p is
// not there it is the path in from's folder that p is missing from: whoever
// runs it asks first whether it runs, and names that path when it doesn't.
func Beside(from string, p Part) string {
	if file, err := p.Beside(from); err == nil {
		return file
	}
	return filepath.Join(filepath.Dir(from), proc.LocalFileName(p.Name))
}

// Typed is the path that p, running from the file at path, is typed by: what
// is written down and read after an update, as a hook's line is, names this
// one. It is path itself where the typed name is missing or starts another
// file, as beside a build under a name of its own.
func Typed(path string, p Part) string {
	typed, err := p.Typed(path)
	if err != nil {
		return path
	}
	a, err := os.Stat(typed)
	if err != nil {
		return path
	}
	if b, err := os.Stat(path); err != nil || !os.SameFile(a, b) {
		return path
	}
	return typed
}

// SameRelease is whether the files at a and b, both p, are typed by one path:
// a program in a Mac's app and the link to it, or that link's and the plain
// program put in its place. False where either is not there.
func SameRelease(a, b string, p Part) bool {
	one, err := p.Typed(a)
	if err != nil {
		return false
	}
	other, err := p.Typed(b)
	return err == nil && one == other
}

// Plain is the name a program is counted and looked up under, by its path or
// its command line's first word: the typed name for one of skein's, under
// either of its names, and the file's own for any other.
func Plain(path string) string {
	for _, p := range All() {
		if p.Named(path) {
			return p.Name
		}
	}
	return proc.LocalProgramName(path)
}
