package read

// A runtime's own keys sit in [runtime.<name>], at project, kind and agent
// level, and which runtime a project runs is [runtime] use = "<name>".
// The reader keeps each block as it was
// written, its keys unparsed with their lines, for the named runtime's
// CheckBlock to judge (spec.KeyOwner): skein's core reads no runtime's keys.
// The old plain runtime = "<name>" is still read as the runtime used; with
// a [runtime] table beside it the file is not TOML, and the reader says so
// in one finding with the fix.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// KeyRuntime is the runtime's table, and the old plain key; KeyUse is the
// key of [runtime] that names the runtime a project runs.
const (
	KeyRuntime = "runtime"
	KeyUse     = "use"
)

// A Block is one [runtime.<name>] table, kept unparsed: each key as TOML
// read it, a table inside it as a map, and where each key was written.
type Block struct {
	Runtime string
	// At is the table's own header; a resolved block's is the last level's
	// that wrote one.
	At      Source
	Keys    map[string]any
	Sources map[string]Source
}

// Runtime is what one file says of the runtime: the one it uses, "" when
// it names none, and each [runtime.<name>] block it holds, by name.
type Runtime struct {
	Use    string
	UseAt  Source
	Blocks map[string]Block
}

// RuntimeBlocks reads src, the file shown as show at level (project, kind
// or agent), for its runtime: [runtime] use, the old runtime = "<name>",
// and every [runtime.<name>] block. A plain runtime beside a [runtime]
// table is one finding naming both lines and the fix, never TOML's error;
// a key of [runtime] other than use and its blocks is a finding.
func RuntimeBlocks(level, show string, src []byte) (Runtime, []Finding, error) {
	if f, ok := runtimeClash(level, show, src); ok {
		return Runtime{}, []Finding{f}, nil
	}
	m, err := Tree(show, src)
	if err != nil {
		return Runtime{}, nil, err
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: level, File: show, Line: lineOf(lines, path)} }
	out := Runtime{Blocks: map[string]Block{}}
	var finds []Finding
	switch v := m[KeyRuntime].(type) {
	case nil:
	case string:
		out.Use, out.UseAt = v, at(KeyRuntime)
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(v)) {
			path := KeyRuntime + "." + name
			switch val := v[name].(type) {
			case map[string]any:
				b := Block{Runtime: name, At: at(path), Keys: val, Sources: map[string]Source{}}
				for k := range val {
					b.Sources[k] = at(path + "." + k)
				}
				out.Blocks[name] = b
			case string:
				if name != KeyUse {
					finds = append(finds, Finding{At: at(path), Key: name, Text: runtimeHolds(name)})
					continue
				}
				out.Use, out.UseAt = val, at(path)
			default:
				finds = append(finds, Finding{At: at(path), Key: name, Text: runtimeHolds(name)})
			}
		}
	default:
		finds = append(finds, Finding{At: at(KeyRuntime), Key: KeyRuntime, Text: `runtime is a table: [runtime] use = "<name>", and the runtime's keys in [runtime.<name>]`})
	}
	slices.SortFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

func runtimeHolds(key string) string {
	return fmt.Sprintf(`[runtime] holds use = "<name>" and the [runtime.<name>] tables, not %s: set it in the runtime's own table`, key)
}

// runtimeClash is the finding for a file that sets runtime = "<name>" at
// its top level and also writes a [runtime] or [runtime.<name>] table: TOML
// refuses the file, so the reader names both lines and the fix instead.
func runtimeClash(level, show string, src []byte) (Finding, bool) {
	plain, table := 0, 0
	header := ""
	name := ""
	var s scan
	for i, line := range strings.Split(string(src), "\n") {
		if s.open() {
			s.feed(line)
			continue
		}
		t := strings.TrimSpace(line)
		switch {
		case t == "" || t[0] == '#':
		case t[0] == '[':
			parts := splitKey(strings.Trim(cut(t), "[] "))
			header = strings.Join(parts, ".")
			if parts[0] == KeyRuntime && table == 0 {
				table = i + 1
			}
		default:
			eq := equals(t)
			if eq < 0 {
				continue
			}
			if header == "" && strings.Join(splitKey(t[:eq]), ".") == KeyRuntime && plain == 0 {
				plain = i + 1
				name = strings.Trim(strings.TrimSpace(cut(t[eq+1:])), `"'`)
			}
			s.feed(t[eq+1:])
		}
	}
	if plain == 0 || table == 0 {
		return Finding{}, false
	}
	return Finding{
		At:  Source{Level: level, File: show, Line: plain},
		Key: KeyRuntime,
		Text: fmt.Sprintf(`runtime = %q and the [runtime] table at line %d can't both be set: write [runtime] use = %q and take out runtime = %q`,
			name, table, name, name),
	}, true
}

// Resolve is the runtime the files say, read in the order given (project,
// kind, agent): the last use set wins, with its source, and the block of
// that runtime is each key from the last level that set it.
func Resolve(files ...Runtime) Runtime {
	out := Runtime{Blocks: map[string]Block{}}
	for _, f := range files {
		if f.Use != "" {
			out.Use, out.UseAt = f.Use, f.UseAt
		}
		for name, b := range f.Blocks {
			r, ok := out.Blocks[name]
			if !ok {
				r = Block{Runtime: name, Keys: map[string]any{}, Sources: map[string]Source{}}
			}
			r.At = b.At
			for k, v := range b.Keys {
				r.Keys[k], r.Sources[k] = v, b.Sources[k]
			}
			out.Blocks[name] = r
		}
	}
	return out
}
