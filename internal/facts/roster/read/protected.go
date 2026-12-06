package read

// [rules.protected_paths]: the paths no allow reaches (11.5, ruling 52).
// They default to the skein folder and the hooks, and anything else, a
// credentials folder, tests or gates (11.6), only where the configuration
// names it, as paths = ["secrets/**", "scripts/hooks/**"]. The reader reads
// a file's list as written, each path with its own line; the defaults are
// in no file, and ResolveProtected adds them, so they stay in one place.
// Every level adds to the class and none takes from it.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// KeyProtectedPaths is the [rules.<key>] that holds the protected paths,
// and KeyPaths its list. Rules reads every other key as a rule.
const (
	KeyProtectedPaths = "protected_paths"
	KeyPaths          = "paths"
)

// The protected paths every roster has, which no file writes (ruling 52):
// the skein folder and the hooks.
const (
	ProtectedSkein = "skein/**"
	ProtectedHooks = "hooks/**"
)

// A ProtectedPath is one protected path: its glob and where it was written,
// the zero Source for a default.
type ProtectedPath struct {
	Path    string
	At      Source
	Default bool
}

// Protected reads [rules.protected_paths] of src, the file shown as show at
// level: its paths as written, each with its line. An absent table is an
// empty list; the defaults are ResolveProtected's. A file TOML cannot parse
// is an error naming its line; a table or a path of the wrong shape is a
// finding, and that path is left out.
func Protected(level, show string, src []byte) ([]ProtectedPath, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	rules, ok := m["rules"].(map[string]any)
	if !ok {
		return nil, nil, nil
	}
	raw, ok := rules[KeyProtectedPaths]
	if !ok {
		return nil, nil, nil
	}
	lines := keyLines(src)
	path := "rules." + KeyProtectedPaths
	at := func(p string) Source { return Source{Level: level, File: show, Line: lineOf(lines, p)} }
	t, ok := raw.(map[string]any)
	if !ok {
		return nil, []Finding{{At: at(path), Key: KeyProtectedPaths, Text: path + ` is a table: [rules.protected_paths] with paths = ["secrets/**"]`}}, nil
	}
	var finds []Finding
	for _, k := range slices.Sorted(maps.Keys(t)) {
		if k != KeyPaths {
			finds = append(finds, Finding{At: at(path + "." + k), Key: KeyProtectedPaths + "." + k,
				Text: fmt.Sprintf("%s holds paths, not %s", path, k)})
		}
	}
	list, ok := t[KeyPaths].([]any)
	if !ok {
		if _, set := t[KeyPaths]; set {
			finds = append(finds, Finding{At: at(path + "." + KeyPaths), Key: KeyProtectedPaths + "." + KeyPaths,
				Text: path + `.paths is a list of paths in quotes, such as ["secrets/**"]`})
		}
		return nil, finds, nil
	}
	keyAt := at(path + "." + KeyPaths)
	text := strings.Split(string(src), "\n")
	var out []ProtectedPath
	from := keyAt.Line
	for _, v := range list {
		p, ok := v.(string)
		if !ok || strings.TrimSpace(p) == "" {
			finds = append(finds, Finding{At: keyAt, Key: KeyProtectedPaths + "." + KeyPaths,
				Text: fmt.Sprintf("%s.paths: %v is not a path in quotes", path, v)})
			continue
		}
		line := elementLine(text, from, p)
		from = line
		out = append(out, ProtectedPath{Path: p, At: Source{Level: level, File: show, Line: line}})
	}
	return out, finds, nil
}

// elementLine is the line, from line from on, that holds p quoted: a path
// of a list written over several lines is told at its own. It is from where
// no line holds it as written, as an escaped one.
func elementLine(text []string, from int, p string) int {
	for n := max(from, 1); n <= len(text); n++ {
		l := text[n-1]
		if strings.Contains(l, `"`+p+`"`) || strings.Contains(l, `'`+p+`'`) {
			return n
		}
	}
	return from
}

// ResolveProtected is the protected paths of a start, from its files
// broadest first (project, then kind, then agent): the defaults first, then
// each file's paths in turn, a path once, where it was first written. A
// level adds to the class and never takes from it.
func ResolveProtected(files ...[]ProtectedPath) []ProtectedPath {
	out := []ProtectedPath{{Path: ProtectedSkein, Default: true}, {Path: ProtectedHooks, Default: true}}
	for _, f := range files {
		for _, p := range f {
			if !slices.ContainsFunc(out, func(o ProtectedPath) bool { return o.Path == p.Path }) {
				out = append(out, p)
			}
		}
	}
	return out
}
