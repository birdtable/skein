// Package paths is how a start's protected paths add up across the project,
// kind and agent files: a deny class, so every level adds to it and none
// takes from it (11.5, ruling 52). A kind file with a shorter list leaves
// the project's paths in force, and a path written to take one out, as
// "!secrets/**", is refused with its line, a default most of all. It reads
// nothing itself: the caller hands in the defaults and what the files'
// readers found, as facts/roster/read.Protected reads them.
package paths

import (
	"fmt"
	"strings"
)

// The levels a protected path is written at, broadest first.
const (
	Project = "project"
	Kind    = "kind"
	Agent   = "agent"
)

// Unprotect is the mark that would take a path out, as a .gitignore's
// negation: "!secrets/**". It is always refused.
const Unprotect = "!"

// A Path is one protected path as the resolver needs it: its glob, the
// level that writes it and where, as file:line, or Default for one no file
// writes.
type Path struct {
	Glob, Level, At string
	Default         bool
}

// A Finding is a path that is refused: where, and why.
type Finding struct {
	At, Text string
}

func (f Finding) String() string { return f.At + ": " + f.Text }

// Resolve is the protected paths of a start: the defaults first, then each
// level's paths broadest first, a glob once, where it was first written. A
// path that tries to take one out is refused, naming its line and what it
// tried to take, and the path stays protected.
func Resolve(defaults []string, levels ...[]Path) ([]Path, []Finding) {
	out := make([]Path, 0, len(defaults))
	for _, g := range defaults {
		out = append(out, Path{Glob: g, Default: true})
	}
	find := func(g string) (Path, bool) {
		for _, p := range out {
			if p.Glob == g {
				return p, true
			}
		}
		return Path{}, false
	}
	var finds []Finding
	for _, ps := range levels {
		for _, p := range ps {
			if g, ok := strings.CutPrefix(p.Glob, Unprotect); ok {
				finds = append(finds, Finding{At: p.At, Text: refusal(p, g, find)})
				continue
			}
			if _, ok := find(p.Glob); !ok {
				out = append(out, p)
			}
		}
	}
	return out, finds
}

// refusal is why p, which writes !g, is refused.
func refusal(p Path, g string, find func(string) (Path, bool)) string {
	why := "protected paths only add up: a file can name more, never fewer"
	if had, ok := find(g); ok && had.Default {
		why = g + " is protected on every roster, and no file takes it out"
	} else if ok {
		why = fmt.Sprintf("%s protects it at %s for every agent under it, and a %s file can't take it out", had.Level, had.At, p.Level)
	}
	return fmt.Sprintf("%s%s is refused: %s", Unprotect, g, why)
}
