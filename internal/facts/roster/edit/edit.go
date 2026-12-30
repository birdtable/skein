package edit

// Edits to skein.toml, for team, adopt, remove and rename:
// one line of [agents] changed, taken out or put in, a [teams.<name>]
// table put in or taken out, a top-level key set. They go through
// npikall/toml-edit, which changes only the bytes an edit names:
// everything else in the file, comments and layout, stays as the person
// wrote it. Each edit returns the file whole; the caller parses it before it
// writes (rostertree.ParseRoster), so an edit that went wrong is a refusal, never a
// broken roster. This file holds what they share; line_entries.go,
// line_teams.go and line_rename.go hold the edits.

import (
	"fmt"
	"slices"
	"strings"

	tomledit "github.com/npikall/toml-edit"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// The tables an edit changes: [agents] and [teams.<name>].
const (
	agentsTable = "agents"
	teamsTable  = "teams"
	leadKey     = "lead" // a team's lead, in its table
)

// put sets path to v, adding the key where it is not there yet.
func put(d *tomledit.Document, path []string, v any) error {
	if _, ok := d.Get(path...); ok {
		return d.Set(path, v)
	}
	return d.Insert(path, v)
}

// An entry is where name's one-line entry under [agents] is in the file:
// its key's bytes and its line, from 1.
type entry struct {
	key  unstable.Range
	line int
}

// entryAt is name's one-line entry under [agents], read by go-toml's
// parser, or why there is none an edit can change.
func entryAt(src []byte, name string) (entry, error) {
	var p unstable.Parser
	p.Reset(src)
	table := ""
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			parts := keyNames(e)
			table = strings.Join(parts, ".")
			if e.Kind == unstable.Table && len(parts) == 2 && parts[0] == agentsTable && parts[1] == name {
				return entry{}, fmt.Errorf("%s is an [agents.%s] table, and only a one-line entry under [agents] is edited: make it one line", name, name)
			}
		case unstable.KeyValue:
			if table != agentsTable {
				continue
			}
			it := e.Key()
			it.Next()
			k := it.Node()
			if string(k.Data) != name || !it.IsLast() {
				continue
			}
			sh := p.Shape(e.Raw)
			if e.Value().Kind != unstable.InlineTable || sh.Start.Line != sh.End.Line {
				return entry{}, fmt.Errorf("%s's entry under [agents] is not one line of the form %s = { ... }", name, name)
			}
			return entry{key: k.Raw, line: sh.Start.Line}, nil
		default: // a comment or a value: no table and no key of its own
		}
	}
	return entry{}, fmt.Errorf("%s has no line under [agents]", name)
}

// keyNames are the parts of e's key.
func keyNames(e *unstable.Node) []string {
	var parts []string
	it := e.Key()
	for it.Next() {
		parts = append(parts, string(it.Node().Data))
	}
	return parts
}

// children are the names of table's tables in src, sorted.
func children(src []byte, table string) []string {
	var out []string
	for path := range tomllines.KeyLines(src) {
		if rest, ok := strings.CutPrefix(path, table+"."); ok && !strings.ContainsAny(rest, ".[") {
			out = append(out, rest)
		}
	}
	slices.Sort(out)
	return out
}
