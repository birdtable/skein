package config

// What check warns about, on top of what it refuses: a file that has grown
// crowded, and a value that sits in the wrong file. A warning never
// fails check; each names the file the value belongs in.

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/machine"
)

// MaxLines is how many lines of keys a config file holds before check calls
// it crowded: the operator's "not crowded", made a number. In skein.toml it
// counts only what could live elsewhere (movable).
const MaxLines = 40

// movable are skein.toml's tables of settings: [defaults], which a kind can
// take over, and the [[agent]] and [[kind]] blocks check --suggest splits
// out. The rest (the project's keys, its phase and gate, its teams, the
// roster one line an agent) can live nowhere else, so a big correct roster
// is not a crowded one.
var movable = []string{"defaults", "agent", "kind"}

// SplitAt is how many agents with settings in [[agent]] blocks it takes
// before check suggests the split: a team of three, a lead and two.
const SplitAt = 3

// HookCap is what Claude takes from one hook string, additionalContext
// among them, before it saves the rest to a file Claude is never asked to
// read (hooks, JSON output). The brief carries the instructions, so they
// have to fit.
const HookCap = 10_000

// A Warning is one thing check found crowded or misplaced.
type Warning struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	Msg  string `json:"message"`
	// Inert is a key set that this version reads and nothing acts on
	// (keyclass.Inert): check names it, and a release has none.
	Inert bool `json:"-"`
}

func (w Warning) String() string {
	if w.Line == 0 {
		return w.File + ": " + w.Msg
	}
	return fmt.Sprintf("%s:%d: %s", w.File, w.Line, w.Msg)
}

// Warnings are every crowding and placement warning over the tree, by file
// and line.
func (t *Tree) Warnings() []Warning {
	var out []Warning
	out = append(out, t.long()...)
	out = append(out, t.repeats()...)
	out = append(out, t.unused()...)
	out = append(out, t.shared()...)
	out = append(out, t.prose()...)
	out = append(out, t.pastMax()...)
	out = append(out, t.unknownKeys()...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return slices.CompactFunc(out, func(a, b Warning) bool { return a == b })
}

// unknownKeys are the keys of every file read that skein does not know,
// outside the security class: the roster's, machine.toml's and the
// settings' in each, read past and told here (#1780).
func (t *Tree) unknownKeys() []Warning {
	out := slices.Clone(t.unknown)
	if t.project != nil {
		for _, u := range t.Formation.Unknown() {
			out = append(out, Warning{File: t.project.show, Line: u.Line, Msg: u.Msg, Inert: u.Inert})
		}
	}
	if t.machine != nil {
		for _, u := range t.Machine.Unknown {
			out = append(out, Warning{File: t.machine.show, Line: u.Line, Msg: u.Msg, Inert: u.Inert})
		}
	}
	return out
}

// pastMax is a machine.toml [git] status_timeout longer than a status read
// takes, said once, so a longer one is not cut short silently (#3517).
func (t *Tree) pastMax() []Warning {
	d := t.Machine.Git.Timeout()
	if t.machine == nil || d <= machine.MaxStatusTimeout {
		return nil
	}
	return []Warning{{File: t.machine.show, Line: formation.LineOf(t.machine.lines, "git.status_timeout"),
		Msg: fmt.Sprintf("git.status_timeout is %s, and a git status read is ended at %s: it is read as %s", t.Machine.Git.StatusTimeout, machine.MaxStatusTimeout, machine.MaxStatusTimeout)}}
}

// long is a file of more than MaxLines lines of keys, and the old single
// file, whose agents carry their own settings.
func (t *Tree) long() []Warning {
	var out []Warning
	for _, s := range t.files {
		n, what := keyCount(s.raw), "keys"
		if s == t.project {
			n, what = t.projectSettings(), "settings"
		}
		if n <= MaxLines {
			continue
		}
		msg := fmt.Sprintf("%d lines of %s, more than %d", n, what, MaxLines)
		switch {
		case s == t.project && len(t.legacy) > 0:
			msg += fmt.Sprintf(": each agent's settings belong in %s/<kind>.toml and %s/<name>.toml; skein check --suggest shows the split", KindsDir, AgentsDir)
		case s == t.project:
			msg += fmt.Sprintf(": [defaults] is what every agent takes, and the rest belongs in its kind, %s/<kind>.toml", KindsDir)
		case s.level == Kind:
			msg += ": a kind this long is two kinds"
		case s.level == Machine:
			msg += ": machine.toml holds this machine's limits only"
		default:
			msg += fmt.Sprintf(": what more than one agent shares belongs in its kind, %s/<kind>.toml", KindsDir)
		}
		out = append(out, Warning{File: s.show, Msg: msg})
	}
	// A small project is left alone: one file is the right size for one or
	// two agents, and the split pays from a team of three.
	if len(t.legacy) >= SplitAt && t.projectSettings() <= MaxLines {
		out = append(out, Warning{File: t.project.show, Msg: fmt.Sprintf("%s set their settings in [[agent]] blocks: skein check --suggest shows them split into %s/ and %s/",
			english.Plural(len(t.legacy), "agent", "agents"), KindsDir, AgentsDir)})
	}
	return out
}

// repeats is a value a level sets to what it would get anyway from the
// levels below it.
func (t *Tree) repeats() []Warning {
	var out []Warning
	check := func(l layer, below []layer) {
		for _, k := range sortedKeys(l) {
			def, _ := keyNamed(k)
			if def.class == Ceiling || def.class == Deny || def.class == Accumulate {
				continue // unused, below, says when a ceiling or a deny does nothing
			}
			v, src, ok := merge(def, below)
			if !ok || !reflect.DeepEqual(v, l[k].v) {
				continue
			}
			out = append(out, Warning{File: l[k].file, Line: l[k].line,
				Msg: fmt.Sprintf("%s = %s is what %s already gives: remove it", k, show(v), src[0])})
		}
	}
	check(t.projectL, []layer{builtin()})
	for _, name := range sortedKeys(t.kinds) {
		if !t.kinds[name].builtin {
			check(t.kinds[name].layer, []layer{builtin(), t.machineL, t.projectL})
		}
	}
	for _, a := range t.Formation.Agents {
		ls := t.levels(a.Name, a.Role)
		check(t.agents[a.Name], ls[:len(ls)-1])
	}
	return out
}

// unused is a value nothing reads: a default every agent sets for itself, a
// kind no agent is and no run can start, a ceiling no stricter than one
// below it, a context its ceiling holds down.
func (t *Tree) unused() []Warning {
	out := t.unusedDefaults()
	out = append(out, t.unusedKinds()...)
	out = append(out, t.unusedCeilings()...)
	return out
}

// unusedDefaults is a project default every agent sets for itself.
func (t *Tree) unusedDefaults() []Warning {
	var out []Warning
	if len(t.Formation.Agents) > 0 {
		for _, k := range sortedKeys(t.projectL) {
			def, _ := keyNamed(k)
			if def.class != Scalar && def.class != Grant {
				continue
			}
			if t.everyAgentSets(k, func(string) bool { return true }, true) {
				v := t.projectL[k]
				out = append(out, Warning{File: v.file, Line: v.line, Msg: fmt.Sprintf("%s is set but unused: every agent's kind or own file sets it", k)})
			}
		}
	}
	return out
}

// unusedKinds is a kind no agent is and no run can start, and a kind's
// value every agent of it sets for itself.
func (t *Tree) unusedKinds() []Warning {
	var out []Warning
	for _, name := range sortedKeys(t.kinds) {
		k := t.kinds[name]
		of := t.ofKind(name)
		if k.builtin {
			continue // a starter costs nothing until an agent is of it
		}
		if len(of) == 0 {
			if _, ttl := k.layer[keyTTL]; !ttl && len(k.layer) > 0 {
				out = append(out, Warning{File: k.file, Line: k.line, Msg: fmt.Sprintf("no agent is of kind %s and it has no ttl for skein run, so nothing reads it", name)})
			}
			continue
		}
		for _, key := range sortedKeys(k.layer) {
			def, _ := keyNamed(key)
			if (def.class == Scalar || def.class == Grant) && !slices.Equal(def.levels, kOnly) &&
				t.everyAgentSets(key, func(kind string) bool { return kind == name }, false) {
				v := k.layer[key]
				out = append(out, Warning{File: v.file, Line: v.line, Msg: fmt.Sprintf("%s is set but unused: every agent of kind %s sets its own", key, name)})
			}
		}
	}
	return out
}

// unusedCeilings is a ceiling no stricter than a more general one, and a
// context its ceiling holds down.
func (t *Tree) unusedCeilings() []Warning {
	var out []Warning
	for _, ls := range t.chains() {
		var tight *value
		for _, l := range ls {
			v, ok := l[keyContextMax]
			if !ok {
				continue
			}
			if tight != nil && v.num() >= tight.num() {
				out = append(out, Warning{File: v.file, Line: v.line, Msg: fmt.Sprintf("context_max %s is set but unused: %s:%d already holds it to %s",
					Thousands(v.num()), tight.file, tight.line, Thousands(tight.num()))})
				continue
			}
			tight = &v
		}
	}
	for _, name := range t.Agents() {
		e, _ := t.Resolve(name)
		for _, n := range e.Notes {
			if strings.HasPrefix(n, "context ") {
				src := e.Sources[keyContext][1]
				out = append(out, Warning{File: src.File, Line: src.Line, Msg: n})
			}
		}
	}
	return out
}

// shared is one value two agents of a kind, or every agent, each set for
// itself: it belongs in the kind, or in [defaults].
func (t *Tree) shared() []Warning {
	var out []Warning
	type set struct {
		v     any
		names []string
		at    []value
	}
	byKind := map[string]map[string]map[string]*set{} // kind, key, value
	for _, a := range t.Formation.Agents {
		for k, v := range t.agents[a.Name] {
			m := byKind[a.Role]
			if m == nil {
				m = map[string]map[string]*set{}
				byKind[a.Role] = m
			}
			if m[k] == nil {
				m[k] = map[string]*set{}
			}
			id := show(v.v)
			if m[k][id] == nil {
				m[k][id] = &set{v: v.v}
			}
			m[k][id].names = append(m[k][id].names, a.Name)
			m[k][id].at = append(m[k][id].at, v)
		}
	}
	for _, kind := range sortedKeys(byKind) {
		for _, k := range sortedKeys(byKind[kind]) {
			for _, id := range sortedKeys(byKind[kind][k]) {
				s := byKind[kind][k][id]
				if len(s.names) < 2 {
					continue
				}
				out = append(out, Warning{File: s.at[0].file, Line: s.at[0].line,
					Msg: fmt.Sprintf("%s = %s is set by %s, each for itself: it belongs in %s/%s.toml", k, id, strings.Join(s.names, " and "), KindsDir, kind)})
			}
		}
	}
	return out
}

// prose is a long string in TOML: instructions are Markdown beside the
// file, and the brief has to carry them inside Claude's hook cap.
func (t *Tree) prose() []Warning {
	var out []Warning
	for _, a := range t.Formation.Agents {
		if v, ok := t.agents[a.Name][keyStartPrompt]; ok && len([]rune(v.str())) > MaxLine {
			out = append(out, Warning{File: v.file, Line: v.line,
				Msg: fmt.Sprintf("start_prompt is %d characters: instructions belong in %s/%s.md", len([]rune(v.str())), AgentsDir, a.Name)})
		}
	}
	for _, name := range t.Kinds() {
		if v, ok := t.kinds[name].layer[keyStartPrompt]; ok && len([]rune(v.str())) > MaxLine {
			out = append(out, Warning{File: v.file, Line: v.line,
				Msg: fmt.Sprintf("start_prompt is %d characters: instructions belong in %s/%s.md", len([]rune(v.str())), KindsDir, name)})
		}
	}
	for _, name := range t.Agents() {
		e, _ := t.Resolve(name)
		total, big := 0, Instruction{}
		for _, in := range e.Instructions {
			total += in.Bytes
			if in.Bytes > big.Bytes {
				big = in
			}
		}
		if total > HookCap {
			out = append(out, Warning{File: big.Path, Msg: fmt.Sprintf("%s's instructions are %s characters together, more than the %s the brief can carry (Claude's hook cap): this one is the largest",
				name, Thousands(total), Thousands(HookCap))})
		}
	}
	return out
}

// everyAgentSets is whether every agent of a kind in passes sets key for
// itself, or, with kinds too, in its kind's file: either way a more general
// value never reaches one.
func (t *Tree) everyAgentSets(key string, in func(kind string) bool, kinds bool) bool {
	n := 0
	for _, a := range t.Formation.Agents {
		if !in(a.Role) {
			continue
		}
		n++
		_, set := t.agents[a.Name][key]
		if k := t.kinds[a.Role]; !set && kinds && k != nil {
			_, set = k.layer[key]
		}
		if !set {
			return false
		}
	}
	return n > 0
}

func (t *Tree) ofKind(kind string) []string {
	var out []string
	for _, a := range t.Formation.Agents {
		if a.Role == kind {
			out = append(out, a.Name)
		}
	}
	return out
}

// chains are each agent's layers, and each kind's with no agent, general
// first, without skein's defaults.
func (t *Tree) chains() [][]layer {
	var out [][]layer
	for _, a := range t.Formation.Agents {
		out = append(out, t.levels(a.Name, a.Role)[1:])
	}
	for _, k := range t.Kinds() {
		if len(t.ofKind(k)) == 0 && !t.kinds[k].builtin {
			out = append(out, t.levels("", k)[1:])
		}
	}
	return out
}

// projectSettings is skein.toml's lines of keys in its movable tables.
func (t *Tree) projectSettings() int {
	by, n := formation.TableLines(t.project.raw), 0
	for _, m := range movable {
		n += by[m]
	}
	return n
}

// keyCount is the lines of src that hold a key or a table, not a comment or
// a blank: a well-commented file is not a crowded one.
func keyCount(src []byte) int {
	n := 0
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		if t != "" && t[0] != '#' {
			n++
		}
	}
	return n
}

// show is v as TOML writes it.
func show(v any) string {
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%q", x)
	case []string:
		q := make([]string, len(x))
		for i, s := range x {
			q[i] = fmt.Sprintf("%q", s)
		}
		return "[" + strings.Join(q, ", ") + "]"
	case int:
		return tomlInt(x)
	}
	return fmt.Sprint(v)
}

// tomlInt is n as a person writes it in TOML: 400_000.
func tomlInt(n int) string { return strings.ReplaceAll(Thousands(n), ",", "_") }
