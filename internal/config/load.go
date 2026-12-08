package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// The folders beside skein.toml that hold a kind's and an agent's files.
const (
	KindsDir  = "kinds"
	AgentsDir = "agents"
)

const (
	extMD   = ".md"
	extTOML = ".toml"
)

// The instruction files beside machine.toml and skein.toml.
const (
	MachineMD = "machine.md"
	ProjectMD = "skein.md"
)

// MaxFile is the most of any one config file read: a person's file of a
// few dozen lines, as machine.toml's reader holds it.
const MaxFile = 1 << 20

// Paths are the two files a tree starts from.
type Paths struct {
	Roster string // skein.toml
	// Machine is machine.toml, "" for none. A path where no file is is
	// none too: a machine with no machine.toml has no machine level.
	Machine string
	// Source is the roster as a plan would write it, read in place of the
	// file at Roster, which names it: nil reads the file (team, remove).
	Source []byte
	// Dirs is skein's folders: machine.toml's [clones] for formation.Load,
	// and the stored configs in the state folder (#3455).
	Dirs paths.Dirs
}

// A Tree is every config file of one project on this machine, read and
// checked: the roster, the machine's, each kind's and each agent's.
type Tree struct {
	Formation *formation.Formation
	Machine   machine.Config

	dir     string
	machine *source // nil when there is no machine.toml
	project *source
	files   []*source

	machineL, projectL layer
	kinds              map[string]*kindDef
	agents             map[string]layer // each agent's own: agents/<name>.toml and its [[agent]] block
	legacy             map[string]bool  // agents whose settings sit in an [[agent]] block
	agentMD            map[string]string
	rosterStart        map[string]bool   // agents whose start is the roster's own line
	cards              map[string]string // an [[agent]]'s card
	machineMD          string
	projectMD          string
	// source is Paths.Source, the roster read in place of its file.
	source []byte
	// dirs is Paths.Dirs.
	dirs paths.Dirs
	// unknown are the settings keys skein does not know, outside the
	// security class: read past, and warned (#1780).
	unknown []Warning
}

// source is one file read: where, what it held, and each key's line.
type source struct {
	path  string // on disk
	show  string // as a person reads it: relative to the roster's repo, or machine.toml
	raw   []byte
	lines map[string]int
	level Level
	name  string // the kind's or the agent's, for kinds/ and agents/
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

func (v value) num() int    { n, _ := v.v.(int); return n }
func (v value) str() string { s, _ := v.v.(string); return s }

// layer is one level's values by key.
type layer map[string]value

type kindDef struct {
	name   string
	layer  layer
	file   string // kinds/x.toml, or skein.toml for an old [[kind]] block
	md     string // kinds/x.md, "" when there is none
	card   string // an [[kind]] block's card
	legacy bool
	// builtin is a starter kind no kinds/<kind>.toml has replaced. It is
	// the kind of an [agents] line only: an [[agent]] block's role never
	// took a starter's values, and still doesn't.
	builtin bool
	line    int
}

var nameOK = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// Load reads and checks every file of the tree. Every problem is returned,
// each with its file and line, never the defaults in its place.
func Load(p Paths) (*Tree, error) {
	var f *formation.Formation
	var err error
	if p.Source != nil {
		f, err = formation.Parse(p.Roster, p.Source)
	} else {
		f, err = formation.Load(p.Dirs, p.Roster)
	}
	if err != nil {
		return nil, err
	}
	t := &Tree{
		Formation: f, dir: filepath.Dir(p.Roster), source: p.Source, dirs: p.Dirs,
		kinds: map[string]*kindDef{}, agents: map[string]layer{}, legacy: map[string]bool{},
		agentMD: map[string]string{}, cards: map[string]string{}, rosterStart: map[string]bool{},
	}
	errs := t.readStarters()
	errs = append(errs, t.readMachine(p.Machine)...)
	errs = append(errs, t.readProject(p.Roster)...)
	errs = append(errs, t.readKinds()...)
	errs = append(errs, t.readAgents()...)
	errs = append(errs, t.checkKindsNamed()...)
	errs = append(errs, t.starts()...)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return t, nil
}

// Dir is the roster repo's folder: skein.toml's.
func (t *Tree) Dir() string { return t.dir }

// Dirs is skein's folders, as Load was handed them.
func (t *Tree) Dirs() paths.Dirs { return t.dirs }

func (t *Tree) read(path, show string, level Level, name string) (*source, map[string]any, error) {
	b, err := t.bytes(path, show, level)
	if err != nil {
		return nil, nil, err
	}
	m := map[string]any{}
	if err := toml.Unmarshal(b, &m); err != nil {
		if de, ok := errors.AsType[*toml.DecodeError](err); ok {
			row, _ := de.Position()
			return nil, nil, fmt.Errorf("%s:%d: %s", show, row, strings.TrimPrefix(de.Error(), "toml: "))
		}
		return nil, nil, fmt.Errorf("%s: %w", show, err)
	}
	s := &source{path: path, show: show, raw: b, lines: formation.KeyLines(b), level: level, name: name}
	t.files = append(t.files, s)
	return s, m, nil
}

// bytes is the file at path, or the roster a plan holds in its place.
func (t *Tree) bytes(path, show string, level Level) ([]byte, error) {
	if level == Project && t.source != nil {
		if len(t.source) > MaxFile {
			return nil, fmt.Errorf("%s: %d bytes, more than the %d a config file may hold", show, len(t.source), MaxFile)
		}
		return t.source, nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > MaxFile {
		return nil, fmt.Errorf("%s: %d bytes, more than the %d a config file may hold", show, st.Size(), MaxFile)
	}
	return machine.ReadTrusted(path, MaxFile)
}

func (t *Tree) readMachine(path string) []error {
	if path == "" {
		return nil
	}
	c, err := machine.ReadConfig(path)
	if errors.Is(err, machine.ErrNoConfig) {
		return nil
	}
	if err == nil {
		err = c.FloorsFit()
	}
	if err != nil {
		return []error{err}
	}
	t.Machine = c
	t.Formation.Clones = c.Clones
	s, m, err := t.read(path, "machine.toml", Machine, "")
	if err != nil {
		return []error{err}
	}
	t.machine = s
	if md := filepath.Join(filepath.Dir(path), MachineMD); exists(md) {
		t.machineMD = md
	}
	var errs []error
	t.machineL, errs = t.settings(table(m, "defaults"), Machine, s, "defaults.", "")
	return errs
}

func (t *Tree) readProject(path string) []error {
	s, m, err := t.read(path, filepath.Base(path), Project, "")
	if err != nil {
		return []error{err}
	}
	t.project = s
	if md := filepath.Join(t.dir, ProjectMD); exists(md) {
		t.projectMD = md
	}
	var errs []error
	var more []error
	t.projectL, more = t.settings(table(m, "defaults"), Project, s, "defaults.", "")
	errs = append(errs, more...)
	errs = append(errs, t.runtimeBlock(t.projectL, m, Project, s, "")...)
	for i, b := range blocks(m, "agent") {
		name, _ := b["name"].(string)
		prefix := fmt.Sprintf("agent[%d].", i)
		if card, ok := b["card"].(string); ok {
			t.cards[name] = card
		}
		if tools, ok := b["tools"]; ok {
			b = maps(b)
			b["allow"] = tools
			delete(b, "tools")
			s.lines[prefix+"allow"] = s.lines[prefix+"tools"]
		}
		l, more := t.settings(b, Agent, s, prefix, name, rosterKeys...)
		errs = append(errs, more...)
		t.agents[name] = l
		if len(l) > 0 {
			t.legacy[name] = true
		}
	}
	for i, b := range blocks(m, "kind") {
		name, _ := b["name"].(string)
		prefix := fmt.Sprintf("kind[%d].", i)
		k := &kindDef{name: name, file: s.show, legacy: true, line: s.lines[fmt.Sprintf("kind[%d]", i)]}
		k.card, _ = b["card"].(string)
		var more []error
		k.layer, more = t.settings(b, Kind, s, prefix, name, "name", "card", keyRuntime)
		errs = append(errs, more...)
		t.kinds[name] = k
	}
	return errs
}

func (t *Tree) readKinds() []error {
	var errs []error
	for _, e := range t.entries(KindsDir) {
		name, ext := e.name, e.ext
		show := KindsDir + "/" + name + ext
		if !nameOK.MatchString(name) {
			errs = append(errs, fmt.Errorf("%s: %q is not a kind's name: lower case letters, digits and -", show, name))
			continue
		}
		k := t.kinds[name]
		if k != nil && k.legacy {
			if ext == extTOML {
				errs = append(errs, fmt.Errorf("%s: kind %s is also an [[kind]] block in %s:%d: keep one, this file", show, name, k.file, k.line))
			} else {
				k.md = show
			}
			continue
		}
		if k == nil || (k.builtin && ext == extTOML) {
			k = &kindDef{name: name, file: KindsDir + "/" + name + ".toml"}
			t.kinds[name] = k
		}
		if ext == extMD {
			k.md = show
			continue
		}
		s, m, err := t.read(filepath.Join(t.dir, KindsDir, name+ext), show, Kind, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		var more []error
		k.layer, more = t.settings(m, Kind, s, "", name, blockSkip(m)...)
		errs = append(errs, more...)
		errs = append(errs, t.runtimeBlock(k.layer, m, Kind, s, name)...)
	}
	return errs
}

func (t *Tree) readAgents() []error {
	var errs []error
	declared := make([]string, len(t.Formation.Agents))
	for i, a := range t.Formation.Agents {
		declared[i] = a.Name
	}
	for _, e := range t.entries(AgentsDir) {
		name, ext := e.name, e.ext
		show := AgentsDir + "/" + name + ext
		if !slices.Contains(declared, name) {
			msg := fmt.Sprintf("%s: %s is not an agent in %s", show, name, t.project.show)
			if s := suggest(name, declared); s != "" {
				msg += ". Did you mean " + s + "?"
			}
			errs = append(errs, errors.New(msg))
			continue
		}
		if ext == extMD {
			t.agentMD[name] = show
			continue
		}
		s, m, err := t.read(filepath.Join(t.dir, AgentsDir, name+ext), show, Agent, name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		l, more := t.settings(m, Agent, s, "", name, blockSkip(m)...)
		errs = append(errs, more...)
		errs = append(errs, t.runtimeBlock(l, m, Agent, s, name)...)
		own := t.agents[name]
		if own == nil {
			own = layer{}
			t.agents[name] = own
		}
		for _, k := range sortedKeys(l) {
			if old, ok := own[k]; ok {
				errs = append(errs, fmt.Errorf("%s:%d: %s is set for %s in %s:%d too: keep one, this file", show, l[k].line, k, name, old.file, old.line))
				continue
			}
			own[k] = l[k]
		}
	}
	return errs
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
					v.file, v.line, a.Name, t.rosterShow(), formation.LineOf(t.project.lines, "agents."+a.Name+".start")))
			}
			continue
		}
		if v, _, ok := merge(def, t.levels(a.Name, a.Role)); ok {
			t.Formation.Agents[i].Start, _ = v.(string)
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
		msg := fmt.Sprintf("%s:%d: agent %s is of kind %s, and there is no %s/%s.toml or .md", t.project.show,
			formation.LineOf(t.project.lines, "agents."+a.Name), a.Name, a.Role, KindsDir, a.Role)
		if s := suggest(a.Role, known); s != "" {
			msg += ". Did you mean " + s + "?"
		}
		errs = append(errs, errors.New(msg))
	}
	return errs
}

type entry struct{ name, ext string }

// entries are the .toml and .md files in the roster repo's folder dir, by
// name. Anything else there is not skein's.
func (t *Tree) entries(dir string) []entry {
	des, err := os.ReadDir(filepath.Join(t.dir, dir))
	if err != nil {
		return nil
	}
	var out []entry
	for _, de := range des {
		ext := filepath.Ext(de.Name())
		if de.IsDir() || (ext != extTOML && ext != extMD) {
			continue
		}
		out = append(out, entry{strings.TrimSuffix(de.Name(), ext), ext})
	}
	// .toml before .md, so a kind's file is read before its card is set.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		return out[i].ext > out[j].ext
	})
	return out
}

// settings reads m's keys as level lv's settings. skip are keys that are
// not settings where m is (an [[agent]] block's roster keys). Every key is
// checked: unknown is an error with the nearest name, one set at a level
// that may not set it is an error naming the file it belongs in.
func (t *Tree) settings(m map[string]any, lv Level, s *source, prefix, owner string, skip ...string) (layer, []error) {
	out := layer{}
	var errs []error
	names := sortedKeys(m)
	sort.SliceStable(names, func(i, j int) bool {
		return formation.LineOf(s.lines, prefix+names[i]) < formation.LineOf(s.lines, prefix+names[j])
	})
	for _, k := range names {
		if slices.Contains(skip, k) {
			continue
		}
		line := formation.LineOf(s.lines, prefix+k)
		at := fmt.Sprintf("%s:%d", s.show, line)
		if isRuntimeKey(k) && !strings.HasPrefix(prefix, keyRuntime+".") {
			errs = append(errs, fmt.Errorf("%s: %s", at, t.moved(k, lv, owner)))
			continue
		}
		if msg, gone := keyclass.Removed(k); gone {
			errs = append(errs, fmt.Errorf("%s: %s", at, msg))
			continue
		}
		if k == keyBudget && lv == Kind {
			if err := t.budget(m[k], s, prefix, line); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", at, err))
			}
			continue
		}
		def, ok := keyNamed(k)
		if w, warned := t.unknownKey(k, ok, lv, s, prefix, line); warned {
			t.unknown = append(t.unknown, w)
			continue
		}
		if !ok || !slices.Contains(def.levels, lv) {
			errs = append(errs, fmt.Errorf("%s: %s", at, t.misplaced(k, def, ok, lv, owner)))
			continue
		}
		raw, whys, why := m[k], map[string]string(nil), ""
		if k == denyKey {
			raw, whys, why = denyEntries(raw)
		}
		if _, ok := raw.(map[string]any); ok && k == keyLauncher {
			why = "is a table of machine.toml's: " + formation.SSHIsTheMachines() // [launcher], the ssh launcher's shape (#4422)
		}
		var v any
		if why == "" {
			v, why = convert(def, raw)
		}
		if why == "" && def.check != nil {
			why = def.check(v)
		}
		if why != "" {
			errs = append(errs, fmt.Errorf("%s: %s %s", at, k, why))
			continue
		}
		val := value{v: v, file: s.show, line: line, level: lv, why: whys}
		if m, ok := v.(map[string]string); ok {
			val.lines = make(map[string]int, len(m))
			for name := range m {
				val.lines[name] = formation.LineOf(s.lines, prefix+k+"."+name)
			}
		}
		out[k] = val
		if msg, inert := keyclass.Inert(k); inert && lv == Kind && s.show != starterShow(s.name) {
			t.unknown = append(t.unknown, Warning{File: s.show, Line: line, Msg: msg, Inert: true}) // a kind's ttl, read and not acted on; a starter's is skein's own
		}
	}
	return out, errs
}

// unknownKey is the warning for k, a key no level takes, at line of s,
// where it is outside the security class: read past, so a file written for
// a newer skein still reads (#1780). warned is false for a known key, one
// misplaced's other cases name, and one in the class, which is refused.
func (t *Tree) unknownKey(k string, known bool, lv Level, s *source, prefix string, line int) (Warning, bool) {
	if known || renamed[k] != "" || (lv == Agent && slices.Contains(rosterKeys, k)) {
		return Warning{}, false
	}
	if keyclass.Refused(strings.Split(prefix+k, "."), nearKey(k, lv)) {
		return Warning{}, false
	}
	return Warning{File: s.show, Line: line, Msg: t.misplaced(k, key{}, false, lv, "")}, true
}

// budget reads a kind's budget, raw, set at line of s: a mode is refused,
// since a version removed it, and per_item is inert, a warning check names.
func (t *Tree) budget(raw any, s *source, prefix string, line int) error {
	m, _ := raw.(map[string]any)
	for _, k := range sortedKeys(m) {
		path := keyBudget + "." + k
		if sub, ok := m[k].(map[string]any); ok && sub["mode"] != nil {
			if msg, gone := keyclass.Removed(path + ".mode"); gone {
				return errors.New(msg)
			}
		}
		msg, ok := keyclass.Inert(path)
		if !ok {
			msg = path + " is not a key skein knows"
		}
		at := formation.LineOf(s.lines, prefix+path)
		if at == 0 {
			at = line
		}
		t.unknown = append(t.unknown, Warning{File: s.show, Line: at, Msg: msg, Inert: ok})
	}
	if m == nil {
		t.unknown = append(t.unknown, Warning{File: s.show, Line: line, Msg: keyBudget + " is not a table: it is budget = { per_item = { tokens = ... } }"})
	}
	return nil
}

// nearKey is the key k likely meant at level lv, "" for none: a setting,
// or in a kind's or an agent's file one of the roster's keys.
func nearKey(k string, lv Level) string {
	names := make([]string, 0, len(keys)+len(rosterKeys))
	for _, d := range keys {
		names = append(names, d.name)
	}
	if lv == Agent || lv == Kind {
		names = append(names, rosterKeys...)
	}
	return suggest(k, names)
}

// misplaced says what is wrong with a key a level does not take, and where
// it goes.
func (t *Tree) misplaced(k string, def key, known bool, lv Level, owner string) string {
	kindFile := KindsDir + "/<kind>.toml"
	if a, ok := t.Formation.Agent(owner); ok && lv == Agent && a.Role != "" {
		kindFile = KindsDir + "/" + a.Role + ".toml"
	}
	switch {
	case !known && lv == Agent && slices.Contains(rosterKeys, k):
		return fmt.Sprintf("%s is the roster's: set it on %s in %s [agents]", k, owner, t.rosterShow())
	case !known && renamed[k] != "":
		return fmt.Sprintf("%s is now %s, Claude's own crossSessionInbound by its name: rename it", k, renamed[k])
	case !known:
		msg := k + " is not a key skein knows"
		if s := nearKey(k, lv); s != "" {
			msg += ". Did you mean " + s + "?"
		}
		return msg
	case lv == Machine:
		return fmt.Sprintf("%s is not this machine's to set: machine.toml holds limits and denies. Set it in %s [defaults] or %s", k, t.rosterShow(), kindFile)
	case slices.Equal(def.levels, kOnly) && lv == Agent && slices.Contains(rosterKeys, k):
		return fmt.Sprintf("%s is the roster's: set it on %s in %s [agents]", k, owner, t.rosterShow())
	case slices.Equal(def.levels, kOnly):
		return fmt.Sprintf("%s is a kind's: set it in %s", k, kindFile)
	}
	return fmt.Sprintf("%s is not set at the %s level", k, lv)
}

func (t *Tree) rosterShow() string {
	if t.project != nil {
		return t.project.show
	}
	return formation.FileName
}

// convert is v as def's type: TOML's int64 as int, an array as []string.
func convert(def key, v any) (any, string) {
	switch def.typ {
	case tString:
		if s, ok := v.(string); ok {
			return s, ""
		}
		return nil, "is a string"
	case tInt:
		if n, ok := v.(int64); ok && n >= -1<<31 && n < 1<<31 {
			return int(n), ""
		}
		return nil, "is a whole number"
	case tBool:
		if b, ok := v.(bool); ok {
			return b, ""
		}
		return nil, "is true or false"
	case tTable:
		tbl, ok := v.(map[string]any)
		if !ok {
			return nil, "is a table of strings, like { NAME = \"value\" }"
		}
		out := make(map[string]string, len(tbl))
		for name, e := range tbl {
			s, ok := e.(string)
			if !ok {
				return nil, fmt.Sprintf("is a table of strings, and %s is not one", name)
			}
			out[name] = s
		}
		return out, ""
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, "is a list of strings"
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok || s == "" {
			return nil, "is a list of strings, none empty"
		}
		out = append(out, s)
	}
	return out, ""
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

func maps(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// RunsWarn is the project of the roster t and the lines an hour of
// runs.jsonl doctor warns above: "" and the default for a roster that
// did not load (nil), whose reading is then the zero one.
func (t *Tree) RunsWarn() (project string, limit int) {
	if t == nil || t.Formation == nil {
		return "", formation.DefaultRunsWarnPerHour
	}
	return t.Formation.Project, t.Formation.RunsWarnLimit()
}
