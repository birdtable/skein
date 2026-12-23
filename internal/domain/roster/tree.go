package roster

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Docs are a project's config files as their reader found them: what a Tree
// is built from. A file that could not be read holds its error, and one that
// is not there is nil.
type Docs struct {
	Dir string // the roster repo's folder: skein.toml's
	// Roster is skein.toml read and checked, which the tree takes: it sets
	// the machine's clones and launcher on it, and each agent's start.
	Roster *Formation
	// Dirs is skein's folders, as the load was handed them.
	Dirs paths.Dirs
	// Machine is machine.toml's own reading, nil where there is none, and
	// MachineFile its keys.
	Machine     *Machine
	MachineFile *File
	Project     File
	// Starters are the starter kinds, which no file holds.
	Starters []File
	// Kinds and Agents are the files of kinds/ and agents/, by name.
	Kinds, Agents []Pair
	// MachineCard and ProjectCard are machine.md and skein.md, and Cards
	// what an [[agent]] block names as its card, by the agent.
	MachineCard, ProjectCard *Card
	Cards                    map[string]Card
	// Print is the stats of every path the load read or looked for.
	Print fingerprint.Print
	// Kept is whether the tree is shared, so it resolves each name once.
	Kept bool
}

// A File is one TOML file read: where, what it held, and each key's line.
type File struct {
	Path string // on disk
	Show string // as a person reads it: relative to the roster's repo, or machine.toml
	Raw  []byte
	Keys map[string]any
	// Lines is each key's line by its dotted path, and Tables the lines of
	// keys in each top-level table.
	Lines, Tables map[string]int
	Level         Level
	Name          string // the kind's or the agent's, for kinds/ and agents/
	// Starter is whether it is a starter kind's, which skein holds and no
	// folder does.
	Starter bool
	Err     error
}

// A Card is one instruction file as a read found it. Unread is one that is
// there and could not be read, never an empty one.
type Card struct {
	InstructionFile
	Unread bool
}

// A Pair is what kinds/ or agents/ holds under one name: its .toml and its
// .md, nil for the one that is not there.
type Pair struct {
	Name string
	File *File
	Card *Card
}

// A Tree is every config file of one project on this machine, read and
// checked: the roster, the machine's, each kind's and each agent's.
type Tree struct {
	Formation *Formation
	// Machine is machine.toml as the tree read it, nil when there is none;
	// MachineOf gives the empty Machine then.
	Machine *Machine

	docs    Docs
	machine *File // nil when there is no machine.toml
	project *File
	files   []*File

	machineL, projectL layer
	kinds              map[string]*kindDef
	agents             map[string]layer // each agent's own: agents/<name>.toml
	agentCards         map[string]*Card // agents/<name>.md
	rosterStart        map[string]bool  // agents whose start is the roster's own line
	// unknown are the settings keys skein does not know, outside the
	// security class: read past, and warned.
	unknown []Warning
	// launchers is Launchers, resolved the first time it is asked.
	launchers func() LauncherNames
	// memo is a kept tree's agents resolved, nil for a tree of a caller's
	// own, which it may change (LoadKept).
	memo *memo
}

// A value is one key as one file sets it.
type value struct {
	v     any // string, int, bool, []string or, for env, map[string]string
	file  string
	line  int
	level Level
	// lines are a table's keys' own lines (env's variables).
	lines map[string]int
	// why is each deny rule's why, where one is written.
	why map[string]string
}

func (v value) num() int    { return as[int](v.v) }
func (v value) str() string { return as[string](v.v) }

// layer is one level's values by key.
type layer map[string]value

type kindDef struct {
	name  string
	layer layer
	file  string // kinds/x.toml
	card  *Card  // kinds/x.md, nil when there is none
	// builtin is a starter kind no kinds/<kind>.toml has replaced. It is
	// the kind of an [agents] line only: an [[agent]] block's role never
	// took a starter's values, and still doesn't.
	builtin bool
	line    int
	// src is the kind's own file, nil for a starter or an [[kind]] block.
	src *File
}

// BuildTree is the tree of d's files, every one checked: every problem is
// returned, each with its file and line, never the defaults in its place.
func BuildTree(d Docs) (*Tree, error) {
	t := &Tree{
		Formation: d.Roster, docs: d,
		kinds: map[string]*kindDef{}, agents: map[string]layer{},
		agentCards: map[string]*Card{}, rosterStart: map[string]bool{},
	}
	t.launchers = sync.OnceValue(t.pickLaunchers)
	if d.Kept {
		t.memo = &memo{by: map[string]Effective{}}
	}
	errs := t.takeStarters()
	errs = append(errs, t.takeMachine()...)
	errs = append(errs, t.takeProject()...)
	errs = append(errs, t.takeKinds()...)
	errs = append(errs, t.takeAgents()...)
	errs = append(errs, t.checkKindsNamed()...)
	errs = append(errs, t.starts()...)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return t, nil
}

// Dir is the roster repo's folder: skein.toml's.
func (t *Tree) Dir() string { return t.docs.Dir }

// Dirs is skein's folders, as Load was handed them.
func (t *Tree) Dirs() paths.Dirs { return t.docs.Dirs }

// Fingerprint is the print of every path the load of t read or looked for,
// taken as the load ended: Moved names the first that no longer reads as it
// did, and a print of a file changed within fingerprint.Settle of the load
// has moved until it is read again. A round's watch starts a round on it, and
// LoadKept reads the tree again on it.
func (t *Tree) Fingerprint() fingerprint.Print { return t.docs.Print }

// takeStarters puts each starter kind in the tree, below any file.
func (t *Tree) takeStarters() []error {
	var errs []error
	for i := range t.docs.Starters {
		f := &t.docs.Starters[i]
		if f.Err != nil {
			errs = append(errs, f.Err)
			continue
		}
		l, more := t.settings(f.Keys, f, "", blockSkip(f.Keys)...)
		errs = append(errs, more...)
		errs = append(errs, t.runtimeBlock(l, f)...)
		t.kinds[f.Name] = &kindDef{name: f.Name, layer: l, file: f.Show, builtin: true}
	}
	return errs
}

// takeMachine is the machine's level: its limits, its denies and its card.
func (t *Tree) takeMachine() []error {
	f := t.docs.MachineFile
	if f == nil {
		return nil
	}
	if f.Err != nil {
		return []error{f.Err}
	}
	t.Machine, t.machine = t.docs.Machine, f
	t.files = append(t.files, f)
	t.Formation.Clones = t.Machine.Clones
	t.Formation.TakeLauncher(t.Machine.MachineLauncher())
	var errs []error
	t.machineL, errs = t.settings(table(f.Keys, "defaults"), f, "defaults.")
	return errs
}

func (t *Tree) takeProject() []error {
	f := &t.docs.Project
	if f.Err != nil {
		return []error{f.Err}
	}
	t.project = f
	t.files = append(t.files, f)
	var errs []error
	t.projectL, errs = t.settings(table(f.Keys, "defaults"), f, "defaults.")
	errs = append(errs, t.runtimeBlock(t.projectL, f)...)
	for i, b := range blocks(f.Keys, "agent") {
		name := as[string](b["name"])
		for _, k := range sortedKeys(b) {
			if slices.Contains(EntryKeys(), k) {
				continue
			}
			at := LineOf(f.Lines, fmt.Sprintf("agent[%d].%s", i, k))
			errs = append(errs, fmt.Errorf("%s:%d: %s in agent %s's [[agent]] block: an agent's settings go in %s/%s.toml, and what its kind shares in %s/<kind>.toml",
				f.Show, at, k, name, AgentsDir, name, KindsDir))
		}
	}
	for i, b := range blocks(f.Keys, "kind") {
		name := as[string](b["name"])
		errs = append(errs, fmt.Errorf("%s:%d: [[kind]] %s: a kind goes in %s/%s.toml, its card in %s/%s.md",
			f.Show, f.Lines[fmt.Sprintf("kind[%d]", i)], name, KindsDir, name, KindsDir, name))
	}
	return errs
}

func (t *Tree) takeKinds() []error {
	var errs []error
	for _, p := range t.docs.Kinds {
		name := p.Name
		if !IsName(name) {
			for _, show := range p.shows() {
				errs = append(errs, fmt.Errorf("%s: %q is not a kind's name: lower case letters, digits and -", show, name))
			}
			continue
		}
		k := t.kinds[name]
		if k == nil || (k.builtin && p.File != nil) {
			k = &kindDef{name: name, file: KindsDir + "/" + name + ".toml"}
			t.kinds[name] = k
		}
		k.card = p.Card
		f := p.File
		if f == nil {
			continue
		}
		if f.Err != nil {
			errs = append(errs, f.Err)
			continue
		}
		t.files = append(t.files, f)
		k.src = f
		var more []error
		k.layer, more = t.settings(f.Keys, f, "", append(blockSkip(f.Keys), keyBudget)...)
		errs = append(errs, more...)
		errs = append(errs, t.runtimeBlock(k.layer, f)...)
	}
	return errs
}

func (t *Tree) takeAgents() []error {
	var errs []error
	declared := t.Agents()
	for _, p := range t.docs.Agents {
		name := p.Name
		if !slices.Contains(declared, name) {
			for _, show := range p.shows() {
				msg := fmt.Sprintf("%s: %s is not an agent in %s", show, name, t.rosterShow())
				if s := nearest.Name(name, declared); s != "" {
					msg += ". Did you mean " + s + "?"
				}
				errs = append(errs, errors.New(msg))
			}
			continue
		}
		if p.Card != nil {
			t.agentCards[name] = p.Card
		}
		f := p.File
		if f == nil {
			continue
		}
		if f.Err != nil {
			errs = append(errs, f.Err)
			continue
		}
		t.files = append(t.files, f)
		l, more := t.settings(f.Keys, f, "", blockSkip(f.Keys)...)
		errs = append(errs, more...)
		errs = append(errs, t.runtimeBlock(l, f)...)
		t.agents[name] = l
	}
	return errs
}

// shows are p's files as a person reads them, its .toml first.
func (p Pair) shows() []string {
	var out []string
	if p.File != nil {
		out = append(out, p.File.Show)
	}
	if p.Card != nil {
		out = append(out, p.Card.Path)
	}
	return out
}

// starts gives each agent the start its kind's or its own file sets where
// the roster's line sets none, so everything that reads the roster's agents
// reads it. The roster's and the agent file's both is refused: keep one.
func (t *Tree) starts() []error {
	var errs []error
	def, _ := keyNamed(keyStart)
	for i, a := range t.Formation.Agents {
		if a.Start != "" {
			t.rosterStart[a.Name] = true
			if v, ok := t.agents[a.Name][keyStart]; ok {
				errs = append(errs, fmt.Errorf("%s:%d: start is set for %s in %s:%d too: keep one",
					v.file, v.line, a.Name, t.rosterShow(), LineOf(t.project.Lines, "agents."+a.Name+".start")))
			}
			continue
		}
		if v, _, ok := merge(def, t.levels(a.Name, a.Role)); ok {
			t.Formation.Agents[i].Start = as[string](v)
		}
	}
	return errs
}

// checkKindsNamed holds an [agents] entry to a declared kind: the rule "an
// instance of a declared kind", and a typo here would start an agent with
// no kind's settings at all.
func (t *Tree) checkKindsNamed() []error {
	var errs []error
	known := sortedKeys(t.kinds)
	for _, a := range t.Formation.Agents {
		if !a.Entry() || t.kinds[a.Role] != nil {
			continue
		}
		msg := fmt.Sprintf("%s:%d: agent %s is of kind %s, and there is no %s/%s.toml or .md", t.project.Show,
			LineOf(t.project.Lines, "agents."+a.Name), a.Name, a.Role, KindsDir, a.Role)
		if s := nearest.Name(a.Role, known); s != "" {
			msg += ". Did you mean " + s + "?"
		}
		errs = append(errs, errors.New(msg))
	}
	return errs
}

// settings reads m's keys, a table of f's, as its level's settings. skip are keys that are
// not settings where m is (an [[agent]] block's roster keys). Every key is
// checked: unknown is an error with the nearest name, one set at a level
// that may not set it is an error naming the file it belongs in.
func (t *Tree) settings(m map[string]any, s *File, prefix string, skip ...string) (layer, []error) {
	out := layer{}
	var errs []error
	names := sortedKeys(m)
	sort.SliceStable(names, func(i, j int) bool {
		return LineOf(s.Lines, prefix+names[i]) < LineOf(s.Lines, prefix+names[j])
	})
	for _, k := range names {
		if slices.Contains(skip, k) {
			continue
		}
		line := LineOf(s.Lines, prefix+k)
		at := fmt.Sprintf("%s:%d", s.Show, line)
		def, read, why := t.placed(k, s, prefix, line)
		if why != "" {
			errs = append(errs, fmt.Errorf("%s: %s", at, why))
			continue
		}
		if !read {
			continue
		}
		v, whys, why := decoded(def, m[k])
		if why != "" {
			errs = append(errs, fmt.Errorf("%s: %s %s", at, k, why))
			continue
		}
		val := value{v: v, file: s.Show, line: line, level: s.Level, why: whys}
		if m, ok := v.(map[string]string); ok {
			val.lines = make(map[string]int, len(m))
			for name := range m {
				val.lines[name] = LineOf(s.Lines, prefix+k+"."+name)
			}
		}
		out[k] = val
		if msg, inert := keyclass.Inert(k); inert && s.Level == LevelKind && !s.Starter {
			t.unknown = append(t.unknown, Warning{File: s.Show, Line: line, Msg: msg, Inert: true}) // a kind's key read and not acted on; a starter's is skein's own
		}
	}
	return out, errs
}

// placed is the setting k is in s, at line, or why s may not set it. read is
// false for a key no level takes that is read past, which is warned.
func (t *Tree) placed(k string, s *File, prefix string, line int) (def Key, read bool, why string) {
	if IsRuntimeKey(k) && !strings.HasPrefix(prefix, keyRuntime+".") {
		return Key{}, false, t.moved(k, s.Level, s.Name)
	}
	if msg, gone := keyclass.Removed(k); gone {
		return Key{}, false, msg
	}
	def, ok := keyNamed(k)
	if w, warned := t.unknownKey(k, ok, s.Level, s, prefix, line); warned {
		t.unknown = append(t.unknown, w)
		return Key{}, false, ""
	}
	if !ok || !slices.Contains(def.Levels, s.Level) {
		return Key{}, false, t.misplaced(k, tableAt(prefix, s.Level), def, ok, s.Level, s.Name)
	}
	return def, true, ""
}

// decoded is raw as def's value, checked, with each deny rule's own why, or
// why it is wrong.
func decoded(def Key, raw any) (v any, whys map[string]string, why string) {
	if def.Name == denyKey {
		raw, whys, why = denyEntries(raw)
	}
	if _, ok := raw.(map[string]any); ok && def.Name == keyLauncher {
		why = "is a table of machine.toml's: " + SSHIsTheMachines() // [launcher], the ssh launcher's shape
	}
	if why == "" {
		v, why = def.Value(raw)
	}
	return v, whys, why
}

// unknownKey is the warning for k, a key no level takes, at line of s,
// where it is outside the security class: read past, so a file written for
// a newer skein still reads. warned is false for a known key, one
// misplaced's other cases name, and one in the class, which is refused.
func (t *Tree) unknownKey(k string, known bool, lv Level, s *File, prefix string, line int) (Warning, bool) {
	if known || RenamedKey(k) != "" || (lv == LevelAgent && slices.Contains(EntryKeys(), k)) {
		return Warning{}, false
	}
	if keyclass.Refused(strings.Split(prefix+k, "."), nearKey(k, lv)) {
		return Warning{}, false
	}
	return Warning{File: s.Show, Line: line, Msg: t.misplaced(k, tableAt(prefix, lv), Key{}, false, lv, "")}, true
}

// nearKey is the key k likely meant at level lv, "" for none: a setting,
// or in a kind's or an agent's file one of the roster's keys.
func nearKey(k string, lv Level) string {
	keys := Keys()
	names := make([]string, 0, len(keys)+len(EntryKeys()))
	for _, d := range keys {
		names = append(names, d.Name)
	}
	if lv == LevelAgent || lv == LevelKind {
		names = append(names, EntryKeys()...)
	}
	return nearest.Name(k, names)
}

// tableAt is the header of the table whose keys' paths begin with prefix. A
// kind's and an agent's file is one table, so its top level is told as the
// file it is; another file's is "".
func tableAt(prefix string, lv Level) string {
	switch {
	case prefix != "":
	case lv == LevelKind:
		return "a kind's file"
	case lv == LevelAgent:
		return "an agent's file"
	default:
		return ""
	}
	return header(strings.TrimSuffix(prefix, "."), false)
}

// misplaced says what is wrong with a key of table, as tableAt names it, that a level
// does not take, and where it goes.
func (t *Tree) misplaced(k, table string, def Key, known bool, lv Level, owner string) string {
	kindFile := KindsDir + "/<kind>.toml"
	if a, ok := t.Formation.Agent(owner); ok && lv == LevelAgent && a.Role != "" {
		kindFile = KindsDir + "/" + a.Role + ".toml"
	}
	switch {
	case !known && lv == LevelAgent && slices.Contains(EntryKeys(), k):
		return fmt.Sprintf("%s is the roster's: set it on %s in %s [agents]", k, owner, t.rosterShow())
	case !known && RenamedKey(k) != "":
		return fmt.Sprintf("%s is now %s, Claude's own crossSessionInbound by its name: rename it", k, RenamedKey(k))
	case !known:
		return unknownKey(k, table, nearKey(k, lv))
	case lv == LevelMachine:
		return fmt.Sprintf("%s is not this machine's to set: machine.toml holds limits and denies. Set it in %s [defaults] or %s", k, t.rosterShow(), kindFile)
	case def.KindOnly() && lv == LevelAgent && slices.Contains(EntryKeys(), k):
		return fmt.Sprintf("%s is the roster's: set it on %s in %s [agents]", k, owner, t.rosterShow())
	case def.KindOnly():
		return fmt.Sprintf("%s is a kind's: set it in %s", k, kindFile)
	}
	return fmt.Sprintf("%s is not set at the %s level", k, lv)
}

func (t *Tree) rosterShow() string {
	if t.project != nil {
		return t.project.Show
	}
	return FileName
}

func table(m map[string]any, name string) map[string]any {
	if t, ok := m[name].(map[string]any); ok {
		return t
	}
	return nil
}

func blocks(m map[string]any, name string) []map[string]any {
	switch b := m[name].(type) {
	case []map[string]any:
		return b
	case []any:
		var out []map[string]any
		for _, e := range b {
			if t, ok := e.(map[string]any); ok {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

// RunsWarn is the project of the roster t and the lines an hour of
// the ledger doctor warns above: "" and the default for a roster that
// did not load (nil), whose reading is then the zero one.
func (t *Tree) RunsWarn() (project string, limit int) {
	if t == nil || t.Formation == nil {
		return "", DefaultRunsWarnPerHour
	}
	return t.Formation.Project, t.Formation.RunsWarnLimit()
}
