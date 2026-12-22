package jobs

// One matcher for the runtime's Bash(...) permission rules: the
// heavy-job rules of machine.toml's [jobs] and the roster's deny rules the
// stand-down hook answers both match here, each against one simple command
// as gate.Commands reads it, never against the joined line.

import (
	"strings"
	"sync"

	"github.com/gobwas/glob"

	"github.com/birdtable/skein/internal/domain/gate"
)

// Rule is whether rule, a Bash(...) permission rule, matches one simple
// command, given as its words. Any other rule form matches nothing.
func Rule(rule string, words []string) bool {
	inner, ok := strings.CutPrefix(rule, "Bash(")
	if !ok || !strings.HasSuffix(inner, ")") {
		return false
	}
	return Pattern(strings.TrimSuffix(inner, ")"), words)
}

// Pattern is whether a Bash rule's inside matches one simple command,
// its words joined by one space. A * is any run of text and everything
// else is literal; a trailing :* is the older spelling of a prefix that
// ends at a word; "npm test *" also matches a bare "npm test", as the runtime's
// rules do. The rule is anchored at the program: a leading * reaches into
// the program word only (a path, a prefix of its name), never into an
// earlier command or the text of a quoted argument.
//
// A rule may name its program with a Windows program's .exe or without
// (gate.Named): words come without it.
func Pattern(p string, words []string) bool {
	prog, rest, more := strings.Cut(p, " ")
	prog, prefix := strings.CutSuffix(prog, ":*")
	named := gate.Named([]string{prog})[0]
	if named == prog {
		return pattern(p, words)
	}
	if prefix {
		named += ":*"
	}
	if more {
		named += " " + rest
	}
	return pattern(p, words) || pattern(named, words)
}

// pattern is Pattern for p as it is written.
func pattern(p string, words []string) bool {
	if len(words) == 0 {
		return false
	}
	cmd := strings.Join(words, " ")
	if pre, ok := strings.CutSuffix(p, ":*"); ok {
		return cmd == pre || strings.HasPrefix(cmd, pre+" ")
	}
	if bare, ok := strings.CutSuffix(p, " *"); ok && cmd == bare {
		return true
	}
	rest := strings.TrimLeft(p, "*")
	if rest == "" {
		return p != ""
	}
	g, ok := compiled(rest)
	if !ok {
		return false
	}
	if rest == p {
		return g.Match(cmd)
	}
	for i := 0; i <= len(words[0]); i++ {
		if g.Match(cmd[i:]) {
			return true
		}
	}
	return false
}

// globs holds each compiled pattern: the hook matches every Bash call.
var globs sync.Map //nolint:gochecknoglobals // cache: each pattern is compiled once, for a hook that matches every Bash call; nil marks one that does not compile

// compiled is p as a glob: each * any run of text, with no separator, and
// every other character literal, so ?, [ and { stay what the runtime reads them as.
func compiled(p string) (*glob.Pattern, bool) {
	if g, ok := globs.Load(p); ok {
		gp, isPattern := g.(*glob.Pattern)
		return gp, isPattern && gp != nil
	}
	parts := strings.Split(p, "*")
	for i, part := range parts {
		parts[i] = glob.QuoteMeta(part)
	}
	g, err := glob.Compile(strings.Join(parts, "*"))
	if err != nil {
		globs.Store(p, (*glob.Pattern)(nil))
		return nil, false
	}
	globs.Store(p, g)
	return g, true
}
