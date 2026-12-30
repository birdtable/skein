package hooks

// What the push and deploy gate holds, as the roster writes it:
// [rules.irreversible] tags and allow_paths (ruling 43). A bash: tag's rest
// is a command pattern, read by the gate's matcher.

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/read"
)

// A Gated is what the gate holds: command rules in the runtime's Bash(...)
// form, and the paths a held push may still carry.
type Gated struct {
	Commands, AllowPaths []string
}

// Rules is what f's gate holds. A table that cannot be read whole is an
// error, so the gate holds as it does for an unread roster.
func Rules(f *roster.Formation) (Gated, error) {
	t, finds, err := read.Irreversible(read.Project, f.Path(), f.Source())
	if err != nil {
		return Gated{}, err
	}
	if len(finds) > 0 {
		return Gated{}, fmt.Errorf("%s", finds[0])
	}
	var g Gated
	for _, tag := range t.Tags {
		line, ok := strings.CutPrefix(strings.TrimSpace(tag.Value), "bash:")
		if !ok {
			return Gated{}, fmt.Errorf("%s:%d: %q is not a bash: tag", tag.At.File, tag.At.Line, tag.Value)
		}
		g.Commands = append(g.Commands, "Bash("+line+")")
	}
	for _, p := range t.AllowPaths {
		g.AllowPaths = append(g.AllowPaths, p.Value)
	}
	return g, nil
}
