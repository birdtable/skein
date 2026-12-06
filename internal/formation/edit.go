package formation

// Edits to skein.toml, for team, adopt, remove and rename:
// one line of [agents] changed, taken out or put in, a [teams.<name>]
// table put in or taken out, a top-level key set. They go through
// npikall/toml-edit, which changes only the bytes an edit names:
// everything else in the file, comments and layout, stays as the person
// wrote it. Each edit returns the file whole; the caller parses it before it
// writes (Parse), so an edit that went wrong is a refusal, never a broken
// roster.

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tomledit "github.com/npikall/toml-edit"
	"github.com/pelletier/go-toml/v2/unstable"
)

// The tables an edit changes: [agents] and [teams.<name>].
const (
	agentsTable = "agents"
	teamsTable  = "teams"
)

// entryKeys are the keys an edit may set on an [agents] line, in the order
// it adds them: a new key goes at the end of the line's braces.
func entryKeys() []string {
	return []string{"kind", "team", "reports_to", "repo", "worktree", "dir", "start", "summary"}
}

// SetEntry is src with name's [agents] line given set's keys, each added or
// replaced, and unset's taken out. The line must be the one-line form,
// `name = { ... }`; a [agents.<name>] table is an error, as is a name with
// no line.
func SetEntry(src []byte, name string, set map[string]string, unset ...string) ([]byte, error) {
	for k := range set {
		if !slices.Contains(entryKeys(), k) {
			return nil, fmt.Errorf("%s is not a key of an [agents] line", k)
		}
	}
	if _, err := entryAt(src, name); err != nil {
		return nil, err
	}
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	for _, k := range unset {
		if err := d.Delete(agentsTable, name, k); err != nil && !errors.Is(err, tomledit.ErrNotFound) {
			return nil, err
		}
	}
	for _, k := range entryKeys() {
		v, ok := set[k]
		if !ok {
			continue
		}
		if err := put(d, []string{agentsTable, name, k}, v); err != nil {
			return nil, err
		}
	}
	return []byte(d.String()), nil
}

// put sets path to v, adding the key where it is not there yet.
func put(d *tomledit.Document, path []string, v any) error {
	if _, ok := d.Get(path...); ok {
		return d.Set(path, v)
	}
	return d.Insert(path, v)
}

// RemoveEntry is src without name's [agents] line.
func RemoveEntry(src []byte, name string) ([]byte, error) {
	if _, err := entryAt(src, name); err != nil {
		return nil, err
	}
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if err := d.Delete(agentsTable, name); err != nil {
		return nil, err
	}
	return []byte(d.String()), nil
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
			parts := keyOf(&p, e)
			table = partNames(parts)
			if e.Kind == unstable.Table && len(parts) == 2 && parts[0].name == agentsTable && parts[1].name == name {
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

// AddTeam is src with [teams.<team>] put in at the end of the file, where
// toml-edit puts a new table. lead is "" for a team without one.
func AddTeam(src []byte, team string, share float64, lead string) ([]byte, error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if _, ok := d.Get(teamsTable, team); ok {
		return nil, fmt.Errorf("there is a [teams.%s] table already", team)
	}
	if err := d.Insert([]string{teamsTable, team, "share"}, share); err != nil {
		return nil, err
	}
	if lead != "" {
		if err := d.Insert([]string{teamsTable, team, "lead"}, lead); err != nil {
			return nil, err
		}
	}
	return []byte(d.String()), nil
}

// RemoveTeam is src without [teams.<team>]: its header, its keys, its
// tables and the comments and blank lines above it.
func RemoveTeam(src []byte, team string) ([]byte, error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if err := d.Delete(teamsTable, team); err != nil {
		if errors.Is(err, tomledit.ErrNotFound) {
			return nil, fmt.Errorf("there is no [teams.%s] table", team)
		}
		return nil, err
	}
	return []byte(d.String()), nil
}

// SetTop is src with the top-level key set to the bare value v, a number,
// the key's line kept where it is and its alignment with it.
func SetTop(src []byte, key, v string) ([]byte, error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if _, ok := d.Get(key); !ok {
		return nil, fmt.Errorf("%s has no top-level line", key)
	}
	var n any
	if i, err := strconv.ParseInt(v, 10, 64); err == nil {
		n = i
	} else if x, err := strconv.ParseFloat(v, 64); err == nil {
		n = x
	} else {
		return nil, fmt.Errorf("%s = %s: the value is not a number", key, v)
	}
	if err := d.Set([]string{key}, n); err != nil {
		return nil, err
	}
	return []byte(d.String()), nil
}

// EntryText is name's one line under [agents], trimmed, "" when it has none.
func EntryText(src []byte, name string) string {
	e, err := entryAt(src, name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.Split(string(src), "\n")[e.line-1])
}

// ShareText is a share as skein.toml holds it: a float, so 1 is 1.0.
func ShareText(share float64) string {
	s := strconv.FormatFloat(share, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// RenameAgent is src with the [agents] line old renamed to, and every
// reports_to under [agents] and every [teams.<team>] lead that named old
// naming to. The line must be the one-line form; a name already in use is
// an error. The key's own bytes are replaced where the parser found them,
// since toml-edit renames no key, and the values go through toml-edit.
func RenameAgent(src []byte, old, to string) ([]byte, error) {
	e, err := entryAt(src, old)
	if err != nil {
		return nil, err
	}
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if _, ok := d.Get(agentsTable, to); ok {
		return nil, fmt.Errorf("%s already has a line under [agents]", to)
	}
	renamed := slices.Concat(src[:e.key.Offset], []byte(to), src[e.key.Offset+e.key.Length:])
	if d, err = tomledit.Parse(string(renamed)); err != nil {
		return nil, err
	}
	for _, under := range [][]string{{agentsTable}, {teamsTable}} {
		key := "reports_to"
		if under[0] == teamsTable {
			key = "lead"
		}
		for _, name := range children(renamed, under[0]) {
			path := []string{under[0], name, key}
			if v, err := d.GetString(path...); err == nil && v == old {
				if err := d.Set(path, to); err != nil {
					return nil, err
				}
			}
		}
	}
	return []byte(d.String()), nil
}

// children are the names of table's tables in src, in the file's order.
func children(src []byte, table string) []string {
	var out []string
	for path := range readLines(src).keys {
		if rest, ok := strings.CutPrefix(path, table+"."); ok && !strings.ContainsAny(rest, ".[") {
			out = append(out, rest)
		}
	}
	slices.Sort(out)
	return out
}
