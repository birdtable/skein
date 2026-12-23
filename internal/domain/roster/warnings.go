package roster

// What check warns about, on top of what it refuses: a file that has grown
// crowded, and a value that sits in the wrong file. A warning never
// fails check; each names the file the value belongs in.

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// MaxLines is how many lines of keys a config file holds before check calls
// it crowded: the operator's "not crowded", made a number. In skein.toml it
// counts only what could live elsewhere (movable).
const MaxLines = 40

// movable is skein.toml's one table of settings: [defaults], which a kind
// can take over. The rest (the project's keys, its phase and gate, its teams, the
// roster one line an agent) can live nowhere else, so a big correct roster
// is not a crowded one.
const movable = "defaults"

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
	out = append(out, t.denyGlobs()...)
	out = append(out, t.noTiers()...)
	out = append(out, t.badLanes()...)
	out = append(out, t.badScratchLimits()...)
	out = append(out, t.RenamedDenies()...)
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
// settings' in each, read past and told here.
func (t *Tree) unknownKeys() []Warning {
	out := slices.Clone(t.unknown)
	if t.project != nil {
		for _, u := range t.Formation.Unknown() {
			out = append(out, Warning{File: t.project.Show, Line: u.Line, Msg: u.Msg, Inert: u.Inert})
		}
	}
	if t.machine != nil && t.Machine != nil {
		for _, u := range t.Machine.Unknown {
			out = append(out, Warning{File: t.machine.Show, Line: u.Line, Msg: u.Msg, Inert: u.Inert})
		}
	}
	return out
}

// noTiers is a roster whose run logs prove no tree (Formation.NoTiers), at its
// [runs], or its land_requires where it has none.
func (t *Tree) noTiers() []Warning {
	if t.project == nil {
		return nil
	}
	said := t.Formation.NoTiers()
	if said == "" {
		return nil
	}
	at := "runs"
	if t.Formation.Runs == nil {
		at = "gate.land_requires"
	}
	return []Warning{{File: t.project.Show, Line: LineOf(t.project.Lines, at), Msg: said}}
}

// pastMax is a machine.toml [git] status_timeout longer than a status read
// takes, said once, so a longer one is not cut short silently.
func (t *Tree) pastMax() []Warning {
	if t.machine == nil || t.Machine == nil {
		return nil
	}
	git := t.Machine.Git
	if git.Timeout() <= MaxStatusTimeout {
		return nil
	}
	return []Warning{{File: t.machine.Show, Line: LineOf(t.machine.Lines, "git.status_timeout"),
		Msg: fmt.Sprintf("git.status_timeout is %s, and a git status read is ended at %s: it is read as %s", git.StatusTimeout, MaxStatusTimeout, MaxStatusTimeout)}}
}

// long is a file of more than MaxLines lines of keys, and the old single
// file, whose agents carry their own settings.
func (t *Tree) long() []Warning {
	var out []Warning
	for _, s := range t.files {
		n, what := keyCount(s.Raw), "keys"
		if s == t.project {
			n, what = t.projectSettings(), "settings"
		}
		if n <= MaxLines {
			continue
		}
		msg := fmt.Sprintf("%d lines of %s, more than %d", n, what, MaxLines)
		switch {
		case s == t.project:
			msg += fmt.Sprintf(": [defaults] is what every agent takes, and the rest belongs in its kind, %s/<kind>.toml", KindsDir)
		case s.Level == LevelKind:
			msg += ": a kind this long is two kinds"
		case s.Level == LevelMachine:
			msg += ": machine.toml holds this machine's limits only"
		default:
			msg += fmt.Sprintf(": what more than one agent shares belongs in its kind, %s/<kind>.toml", KindsDir)
		}
		out = append(out, Warning{File: s.Show, Msg: msg})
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
			if def.Class == Strictest || def.Class == Deny || def.Class == Accumulate {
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
			if def.Class != Override && def.Class != Grant {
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
			if _, hasMax := k.layer[keyMax]; !hasMax && len(k.layer) > 0 {
				out = append(out, Warning{File: k.file, Line: k.line, Msg: fmt.Sprintf("no agent is of kind %s and it has no max for skein agent run, so nothing reads it", name)})
			}
			continue
		}
		for _, key := range sortedKeys(k.layer) {
			def, _ := keyNamed(key)
			if (def.Class == Override || def.Class == Grant) && !def.KindOnly() &&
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
		e, err := t.Resolve(name)
		if err != nil {
			continue // no name of the tree's own is one Resolve lacks
		}
		for _, n := range e.Notes {
			if strings.HasPrefix(n, "context ") {
				src := e.Sources[keyContext][1]
				out = append(out, Warning{File: src.File, Line: src.Line, Msg: n})
			}
		}
	}
	return out
}

// alike is one value of a key, and the agents of a kind that each set it.
type alike struct {
	names []string
	at    []value
}

// shared is one value two agents of a kind, or every agent, each set for
// itself: it belongs in the kind, or in [defaults].
func (t *Tree) shared() []Warning {
	var out []Warning
	byKind := t.setAlike()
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

// setAlike is what the agents' own files set, by kind, by key and by the
// value as TOML writes it.
func (t *Tree) setAlike() map[string]map[string]map[string]*alike {
	out := map[string]map[string]map[string]*alike{}
	for _, a := range t.Formation.Agents {
		for k, v := range t.agents[a.Name] {
			if out[a.Role] == nil {
				out[a.Role] = map[string]map[string]*alike{}
			}
			if out[a.Role][k] == nil {
				out[a.Role][k] = map[string]*alike{}
			}
			id := show(v.v)
			s := out[a.Role][k][id]
			if s == nil {
				s = &alike{}
				out[a.Role][k][id] = s
			}
			s.names, s.at = append(s.names, a.Name), append(s.at, v)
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
		e, err := t.Resolve(name)
		if err != nil {
			continue // no name of the tree's own is one Resolve lacks
		}
		total, big := 0, InstructionFile{}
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

// projectSettings is skein.toml's lines of keys in its movable table.
func (t *Tree) projectSettings() int {
	return t.project.Tables[movable]
}

// keyCount is the lines of src that hold a key or a table, not a comment or
// a blank: a well-commented file is not a crowded one.
func keyCount(src []byte) int {
	n := 0
	for line := range strings.SplitSeq(string(src), "\n") {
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
