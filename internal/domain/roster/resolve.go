package roster

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// ErrNoAgent is a name that is neither an agent nor a kind.
var ErrNoAgent = errors.New("no such agent or kind")

// Agents are the roster's agents, in its order.
func (t *Tree) Agents() []string {
	out := make([]string, len(t.Formation.Agents))
	for i, a := range t.Formation.Agents {
		out[i] = a.Name
	}
	return out
}

// Kinds are the declared kinds, by name.
func (t *Tree) Kinds() []string { return sortedKeys(t.kinds) }

// Resolve is name's effective config: a roster agent's, or an instance's of
// the kind called name.
// A kept tree resolves each name once (LoadKept), and each caller gets a
// copy of its own.
func (t *Tree) Resolve(name string) (Effective, error) {
	if e, ok := t.resolved(name); ok {
		return e.Clone(), nil
	}
	if a, ok := t.Formation.Agent(name); ok {
		return t.remember(name, t.resolve(a.Name, a.Role, a.Summary, t.Formation.RuntimeOf(a.Runtime))), nil
	}
	if k := t.kinds[name]; k != nil {
		return t.remember(name, t.resolve("", name, "", t.Formation.RuntimeOf(""))), nil
	}
	msg := fmt.Sprintf("%s: %s is not an agent or a kind in %s", name, name, t.rosterShow())
	if s := nearest.Name(name, append(t.Agents(), t.Kinds()...)); s != "" {
		msg += ". Did you mean " + s + "?"
	}
	return Effective{}, fmt.Errorf("%w: %s", ErrNoAgent, msg)
}

// levels are name's layers, general first.
func (t *Tree) levels(agent, kind string) []layer {
	ls := []layer{builtin(), t.machineL, t.projectL}
	if k := t.kinds[kind]; k != nil && (!k.builtin || t.entry(agent)) {
		ls = append(ls, k.layer)
	}
	if agent != "" {
		ls = append(ls, t.agents[agent])
	}
	return ls
}

// entry is whether agent is an [agents] line, or "" for an instance: the
// two a starter kind applies to.
func (t *Tree) entry(agent string) bool {
	if agent == "" {
		return true
	}
	a, ok := t.Formation.Agent(agent)
	return ok && a.Entry()
}

// builtinFile is what a built-in value says set it.
const builtinFile = "skein's default"

// builtin is skein's own defaults: Remote Control on. Every
// other key unset is Claude's own default, which skein does not restate.
func builtin() layer {
	return layer{keyRemote: {v: true, file: builtinFile, level: LevelBuiltin}}
}

func (t *Tree) resolve(agent, kind, summary, runtime string) Effective {
	e := Effective{
		Schema: EffectiveSchema, Project: t.Formation.Project, Agent: agent, Kind: kind,
		Runtime: runtime, Skein: t.Formation.Skein, Sources: map[string][]Source{},
		Allow: []string{}, Deny: []string{}, MCPDeny: []string{}, AddDirs: []string{}, Plugins: []string{},
		Instructions: []InstructionFile{},
		Record:       t.Formation.Record,
	}
	ls := t.levels(agent, kind)
	got := merged{}
	for _, def := range Keys() {
		if def.Type == TypeTable {
			continue
		}
		v, src, ok := merge(def, ls)
		if !ok {
			continue
		}
		got[def.Name] = v
		e.Sources[def.Name] = src
	}
	if src, ok := t.machineLauncher(); ok {
		got[keyLauncher], e.Sources[keyLauncher] = t.Formation.Launcher, []Source{src}
	}
	got.into(&e)
	t.fromRoster(&e, summary)
	env(&e, ls)
	e.Denies = denyRules(ls)
	holdRenamed(&e)
	t.hold(&e)
	t.instructions(&e)
	e.Hash = e.Digested()
	return e
}

// merged is one agent's values by key, every level merged: a key no level
// sets is not in it.
type merged map[string]any

// as is v as a T, T's zero value where it is none: a merged value is of its
// key's type, and one no level set is unset.
func as[T any](v any) T {
	if x, ok := v.(T); ok {
		return x
	}
	var zero T
	return zero
}

// given is v as a T of its own, nil where no level set it.
func given[T any](v any) *T {
	x, ok := v.(T)
	if !ok {
		return nil
	}
	return &x
}

// list is k's list, empty where no level sets it. One the levels set and left
// empty stays as the merge made it, nil for a deny: the digest tells the two
// apart, and a start's recorded hash holds it.
func (m merged) list(k string) []string {
	if l, ok := m[k].([]string); ok {
		return l
	}
	return []string{}
}

// into sets e's fields from m, each from its key.
func (m merged) into(e *Effective) {
	str := func(k string) string { return as[string](m[k]) }
	num := func(k string) int { return as[int](m[k]) }
	e.Model, e.Effort, e.SubagentModel, e.Mode = str(keyModel), str("effort"), str("subagent_model"), str(keyMode)
	e.Account, e.IdleTimeout, e.StartPrompt = str(keyAccount), str("idle_timeout"), str("start_prompt")
	e.Launcher, e.ParkAfter, e.IdleNoticeAfter = str(keyLauncher), str(keyParkAfter), str(keyIdleNotice)
	e.Inbound, e.MessageMax = str(keyInbound), num(keyMessageMax)
	e.MessageWindow, e.MessageCeiling = str(keyMessageWindow), num(keyMessageCeiling)
	e.AskMode, e.AccountDialog = str(keyAskMode), str(keyAccountDialog)
	e.ContextWarn, e.ContextWindow = num(keyContextWarn), str(keyContextWindow)
	e.Context, e.ContextMax, e.ResumeMax, e.Priority = num(keyContext), num(keyContextMax), num(keyResumeMax), num("priority")
	e.RemoteControl, e.AccountResume = as[bool](m[keyRemote]), as[bool](m[keyAccountResume])
	e.Chrome, e.ClaudeAISkills, e.MCPStrict = given[bool](m[keyChrome]), given[bool](m[keyClaudeAISkills]), given[bool](m[keyMCPStrict])
	e.Allow, e.Deny, e.MCPDeny, e.AddDirs, e.Plugins = m.list("allow"), m.list("deny"), m.list("mcp_deny"), m.list("add_dirs"), m.list(keyPlugins)
	// unset is nil in these three, and an empty list is none
	e.MCP, e.PluginsEnabled, e.SkillsEnabled = as[[]string](m[keyMCP]), as[[]string](m[keyPluginsEnabled]), as[[]string](m[keySkillsEnabled])
	e.Start, e.Summary = str(keyStart), str(keySummary)
	e.Limits = Limits{KindMax: num(keyMax), Worktree: as[bool](m[keyWorktree])}
}

// fromRoster sets what skein.toml's own lines say of e's agent, and the
// fleet's values with where each is set.
func (t *Tree) fromRoster(e *Effective, summary string) {
	at := func(lv Level, path string) []Source {
		return []Source{{Level: lv.String(), File: t.rosterShow(), Line: LineOf(t.project.Lines, path)}}
	}
	if a, ok := t.Formation.Agent(e.Agent); ok && t.rosterStart[e.Agent] {
		e.Start, e.Sources[keyStart] = a.Start, at(LevelAgent, "agents."+e.Agent+".start")
	}
	if summary != "" {
		e.Summary, e.Sources[keySummary] = summary, at(LevelAgent, "agents."+e.Agent)
	}
	// unset, these two still show a value (WarnShare, RiseWindow), so they name
	// whose it is. Sources alone: a value set here would move the config's hash.
	for _, k := range []string{keyContextWarn, keyContextWindow} {
		if _, ok := e.Sources[k]; !ok {
			e.Sources[k] = []Source{{Level: LevelBuiltin.String(), File: builtinFile}}
		}
	}
	e.Limits.Cap = t.Formation.Cap
	e.Sources["cap"], e.Sources["skein"] = at(LevelProject, "cap"), at(LevelProject, "skein")
	e.Sources[keyRuntime] = []Source{{Level: LevelBuiltin.String(), File: builtinFile}}
	if src := at(LevelProject, keyRuntime); src[0].Line > 0 {
		e.Sources[keyRuntime] = src
	}
	if c := t.machineCap(); c != nil && *c < e.Limits.Cap {
		e.Limits.Cap = *c
		e.Sources["cap"] = []Source{{Level: LevelMachine.String(), File: t.machine.Show, Line: LineOf(t.machine.Lines, "cap")}}
	}
}

// env merges the levels' env tables by variable name, general first, so
// the narrowest level that sets a name wins it, and each name's source is
// the file and line of the level that won.
func env(e *Effective, ls []layer) {
	for _, l := range ls {
		v, ok := l[keyEnv]
		if !ok {
			continue
		}
		for name, val := range as[map[string]string](v.v) {
			if e.Env == nil {
				e.Env = map[string]string{}
			}
			e.Env[name] = val
			line := v.lines[name]
			if line == 0 {
				line = v.line
			}
			e.Sources[keyEnv+"."+name] = []Source{{Level: v.level.String(), File: v.file, Line: line}}
		}
	}
}

// hold applies the ceilings and the denies to what the scalars and grants
// chose, and says so in Notes, with a project that tells no person.
func (t *Tree) hold(e *Effective) {
	if e.ContextMax > 0 && e.Context > e.ContextMax {
		asked := e.Sources[keyContext][0]
		ceil := e.Sources[keyContextMax][0]
		e.Notes = append(e.Notes, fmt.Sprintf("context %s from %s is above context_max %s from %s, so it is %s",
			Thousands(e.Context), asked, Thousands(e.ContextMax), ceil, Thousands(e.ContextMax)))
		e.Context = e.ContextMax
		e.Sources[keyContext] = []Source{ceil, asked}
	}
	if t.Formation.Notify.TellsNoPerson() {
		e.Notes = append(e.Notes, "notices to a person: none, by skein.toml")
	}
	if e.MCP != nil && len(e.MCPDeny) > 0 {
		kept := []string{}
		for _, s := range e.MCP {
			if slices.Contains(e.MCPDeny, s) {
				e.Notes = append(e.Notes, fmt.Sprintf("mcp %s from %s is denied by mcp_deny, so it is not passed", s, e.Sources[keyMCP][0]))
				continue
			}
			kept = append(kept, s)
		}
		e.MCP = kept
	}
}

// machineCap is machine.toml's [cap], nil when it sets none or there is no
// machine.toml.
func (t *Tree) machineCap() *int {
	if t.Machine == nil || t.machine == nil {
		return nil
	}
	return t.Machine.Cap
}

// instructions are the Markdown files of each level that has one, general
// first: an agent's own before the card its [[agent]] block names.
func (t *Tree) instructions(e *Effective) {
	cards := []*Card{t.docs.MachineCard, t.docs.ProjectCard}
	if k := t.kinds[e.Kind]; k != nil {
		cards = append(cards, k.card)
	}
	if own := t.agentCards[e.Agent]; own != nil {
		cards = append(cards, own)
	} else if c, ok := t.docs.Cards[e.Agent]; ok {
		cards = append(cards, &c)
	}
	for _, c := range cards {
		if c == nil {
			continue
		}
		if c.Unread {
			e.Unread = append(e.Unread, c.Path)
		}
		e.Instructions = append(e.Instructions, c.InstructionFile)
	}
}

// merge is def's value over the layers, general first, and where it came
// from. ok is false when no layer sets it.
func merge(def Key, ls []layer) (any, []Source, bool) {
	var out any
	var src []Source
	set := false
	for _, l := range ls {
		v, ok := l[def.Name]
		if !ok {
			continue
		}
		s := Source{Level: v.level.String(), File: v.file, Line: v.line}
		switch def.Class {
		case Override, Grant:
			out, src = owned(v.v), []Source{s}
		case Strictest:
			if !set || v.num() < as[int](out) {
				out, src = v.v, []Source{s}
			}
		case Deny, Accumulate:
			out, src = joined(as[[]string](out), as[[]string](v.v)), append(src, s)
		case Locked:
			if !set { // the most general level that sets it holds
				out, src = owned(v.v), []Source{s}
			}
		}
		set = true
	}
	if l, ok := out.([]string); ok && def.Class == Deny {
		slices.Sort(l)
	}
	return out, src, set
}

// joined is have with each of more it lacks, in a list of its own.
func joined(have, more []string) []string {
	out := slices.Clone(have)
	for _, x := range more {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// owned is v as the caller's own: a list or a map copied, since the tree it
// came from is kept across commands (Kept) and read by each.
func owned(v any) any {
	switch x := v.(type) {
	case []string:
		return slices.Clone(x)
	case map[string]string:
		return maps.Clone(x)
	}
	return v
}

// Declared are the kinds the project declares, in a file or a block, and
// the starters an agent is of: what check counts.
func (t *Tree) Declared() []string {
	var out []string
	for _, k := range t.Kinds() {
		if !t.kinds[k].builtin || slices.ContainsFunc(t.ofKind(k), t.entry) {
			out = append(out, k)
		}
	}
	return out
}

// HasKindFile is whether the project declares kind itself, in a
// kinds/<kind>.toml, rather than leaving it to a
// starter or to nothing.
func (t *Tree) HasKindFile(kind string) bool {
	k := t.kinds[kind]
	return k != nil && !k.builtin && k.layer != nil
}
