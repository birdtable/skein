package read

// [rules.irreversible]: the command lines a phase holds and the paths a held
// push may still carry (11.6, ruling 43). tags are the gated lines, in the
// tag form of domain/roster/tags, as tags = ["bash:git push*"]; allow_paths the paths a push
// in a held phase may carry, as allow_paths = ["docs/**"]. An empty or
// absent table gates nothing: no line is gated by default.
//
// The old [gate] commands and [gate] allow_paths are not read (skein-6, a
// moved key is refused, never read): a file that sets one is refused at its
// line, naming the key that took its place, as deprecate's table of moved
// keys records. [gate]'s other keys are not this reader's.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// KeyIrreversible is the [rules.<key>] that holds the gated lines, and
// KeyTags and KeyAllowPaths its two lists. Rules reads every other key as a
// rule.
const (
	KeyIrreversible = "irreversible"
	KeyTags         = "tags"
	KeyAllowPaths   = "allow_paths"
)

// The old [gate] keys the table replaces, refused where a file sets them.
const (
	keyGate         = "gate"
	keyGateCommands = "commands"
)

// A Gated is one entry of [rules.irreversible]: a tag or a path, and the
// line it was written on.
type Gated struct {
	Value string
	At    Source
}

// Irreversibles is a file's [rules.irreversible]: its tags and its
// allow_paths, each as written, with its line.
type Irreversibles struct {
	Tags, AllowPaths []Gated
}

// Irreversible reads [rules.irreversible] of src, the file shown as show at
// level. An absent or empty table gates nothing. A file TOML cannot parse
// is an error naming its line; a table, a key or an entry of the wrong
// shape is a finding and is left out, and an old [gate] commands or [gate]
// allow_paths is a finding at its line that names the key to write instead.
func Irreversible(level, show string, src []byte) (Irreversibles, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return Irreversibles{}, nil, err
	}
	lines := keyLines(src)
	at := func(p string) Source { return Source{Level: level, File: show, Line: lineOf(lines, p)} }
	finds := legacyGate(m, at)
	rules, ok := m["rules"].(map[string]any)
	if !ok {
		return Irreversibles{}, finds, nil
	}
	raw, ok := rules[KeyIrreversible]
	if !ok {
		return Irreversibles{}, finds, nil
	}
	path := "rules." + KeyIrreversible
	t, ok := raw.(map[string]any)
	if !ok {
		return Irreversibles{}, append(finds, Finding{At: at(path), Level: level, Key: KeyIrreversible,
			Text: path + ` is a table: [rules.irreversible] with tags = ["bash:git push*"]`}), nil
	}
	for _, k := range slices.Sorted(maps.Keys(t)) {
		if k != KeyTags && k != KeyAllowPaths {
			finds = append(finds, Finding{At: at(path + "." + k), Level: level, Key: KeyIrreversible + "." + k,
				Text: fmt.Sprintf("%s holds %s and %s, not %s", path, KeyTags, KeyAllowPaths, k)})
		}
	}
	r := gatedFile{level: level, show: show, text: strings.Split(string(src), "\n"), at: at}
	var out Irreversibles
	var f []Finding
	out.Tags, f = r.list(t, KeyTags, `["bash:git push*"]`)
	finds = append(finds, f...)
	out.AllowPaths, f = r.list(t, KeyAllowPaths, `["docs/**"]`)
	finds = append(finds, f...)
	return out, finds, nil
}

// gatedFile is the file a [rules.irreversible] is read from: its level, the
// name it is shown as, its lines, and where a key path was written.
type gatedFile struct {
	level, show string
	text        []string
	at          func(string) Source
}

// list reads t's list key, each entry with its own line; an entry or a
// list of the wrong shape is a finding, and is left out.
func (r gatedFile) list(t map[string]any, key, example string) ([]Gated, []Finding) {
	level, show, text, at := r.level, r.show, r.text, r.at
	raw, set := t[key]
	if !set {
		return nil, nil
	}
	path := "rules." + KeyIrreversible + "." + key
	keyAt := at(path)
	list, ok := raw.([]any)
	if !ok {
		return nil, []Finding{{At: keyAt, Level: level, Key: KeyIrreversible + "." + key,
			Text: path + " is a list in quotes, such as " + example}}
	}
	var out []Gated
	var finds []Finding
	from := keyAt.Line
	for _, v := range list {
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			finds = append(finds, Finding{At: keyAt, Level: level, Key: KeyIrreversible + "." + key,
				Text: fmt.Sprintf("%s: %v is not an entry in quotes", path, v)})
			continue
		}
		line := elementLine(text, from, s)
		from = line
		out = append(out, Gated{Value: s, At: Source{Level: level, File: show, Line: line}})
	}
	return out, finds
}

// legacyGate is a finding for each old [gate] key the table replaced that m
// sets, at its line, naming the key to write: it is refused, never read.
func legacyGate(m map[string]any, at func(string) Source) []Finding {
	gate, ok := m[keyGate].(map[string]any)
	if !ok {
		return nil
	}
	var finds []Finding
	for _, k := range []string{keyGateCommands, KeyAllowPaths} {
		if _, set := gate[k]; !set {
			continue
		}
		now := KeyTags
		if k == KeyAllowPaths {
			now = KeyAllowPaths
		}
		a := at(keyGate + "." + k)
		finds = append(finds, Finding{At: a, Level: a.Level, Key: keyGate + "." + k,
			Text: fmt.Sprintf("[%s] %s is not read: write it as [rules.%s] %s", keyGate, k, KeyIrreversible, now)})
	}
	return finds
}
