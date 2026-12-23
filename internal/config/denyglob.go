package config

// The deny globs check warns on (G-599): a plain Bash deny with a flag between
// wildcards is the runtime's glob over the whole command line, so it refuses a
// commit that skips no hook when a command chained after it takes a flag of the
// same letter. Each one is told at its list's line, with the [rules] table that
// holds the flag on each command's argv instead (domain/roster.CheckDenyGlobs).

import (
	"strings"

	denyrule "github.com/birdtable/skein/internal/domain/roster"
)

// denyGlobs is a warning for each such glob in machine.toml, the roster, the
// kinds and the agents' own files, at the line of the list that holds it.
func (t *Tree) denyGlobs() []Warning {
	var out []Warning
	for _, f := range denyrule.CheckDenyGlobs(t.plainDenies()) {
		out = append(out, Warning{File: f.File, Line: f.Line, Msg: f.Pattern + ": " + strings.TrimSuffix(denyrule.DenyGlobText+":\n"+f.Suggestion, "\n")})
	}
	return out
}

// plainDenies is every rule of a deny list in those files, each at the line
// of its list.
func (t *Tree) plainDenies() []denyrule.DenyGlob {
	levels := []layer{t.machineL, t.projectL}
	for _, k := range t.Kinds() {
		levels = append(levels, t.kinds[k].layer)
	}
	for _, a := range sortedKeys(t.agents) {
		levels = append(levels, t.agents[a])
	}
	var denies []denyrule.DenyGlob
	for _, l := range levels {
		v, set := l[denyKey]
		if !set {
			continue
		}
		rules, ok := v.v.([]string)
		if !ok {
			continue // a deny that is no list is the list's own reader's to refuse
		}
		for _, r := range rules {
			denies = append(denies, denyrule.DenyGlob{File: v.file, Line: v.line, Pattern: r})
		}
	}
	return denies
}
