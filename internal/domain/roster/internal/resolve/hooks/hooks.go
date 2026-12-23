// Package hooks is how a team's hooks add up across the project, kind and
// agent files: each level adds its own, and a hook the project declares runs
// for every agent, so a kind or agent file can't drop it or weaken it by
// declaring a hook of its name (the accumulate class with the tamper guard).
// It reads nothing itself: the caller hands in what the files' readers
// found.
package hooks

import "fmt"

// The levels a hook is declared at, broadest first.
const (
	Project = "project"
	Kind    = "kind"
	Agent   = "agent"
)

// A Hook is one declared hook as the resolver needs it: its name, the level
// that declares it, and where, as file:line.
type Hook struct {
	Name, Level, At string
}

// A Finding is a hook that is refused: where, and why.
type Finding struct {
	At, Text string
}

func (f Finding) String() string { return f.At + ": " + f.Text }

// Resolve is the hooks an agent runs: the project's, then its kind's, then
// its own, each in the order its file writes them. A kind or agent hook
// with the name of a project hook is refused, naming both lines, and the
// project's runs as the project wrote it.
func Resolve(project, kind, agent []Hook) ([]Hook, []Finding) {
	out := make([]Hook, 0, len(project)+len(kind)+len(agent))
	declared := make(map[string]Hook, len(project))
	for _, h := range project {
		declared[h.Name] = h
		out = append(out, h)
	}
	var finds []Finding
	for _, hs := range [][]Hook{kind, agent} {
		for _, h := range hs {
			if p, ok := declared[h.Name]; ok {
				finds = append(finds, Finding{At: h.At, Text: fmt.Sprintf(
					"hook %s is refused: %s declares it for every agent, and a %s file can't drop or change a hook of the fleet's; give this one a name of its own",
					h.Name, p.At, h.Level)})
				continue
			}
			out = append(out, h)
		}
	}
	return out, finds
}
