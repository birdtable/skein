package config

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	stdmaps "maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
)

// Schema is the effective config's shape, in config show --json and in
// each stored config/<hash>.json. A field removed or retyped raises it.
const Schema = 1

// Effective is one agent's config, every level merged: what the
// launch line, the brief and the guards are built from. Nothing else resolves a setting. A zero string or number is
// unset: Claude's own default applies, and skein passes nothing for it.
type Effective struct {
	Schema  int    `json:"schema"`
	Project string `json:"project"`
	// Agent is the roster agent, "" for an instance of a kind (skein run).
	Agent string `json:"agent,omitempty"`
	// Kind is the agent's kind (an [[agent]] block's role).
	Kind    string `json:"kind"`
	Runtime string `json:"runtime"`
	// Skein is the version the project pins.
	Skein string `json:"skein"`

	// Record is the project's [record], the same for every agent. Unset is
	// left out of the hash, so a project that never set it keeps its
	// configs' hashes.
	Record *formation.Record `json:"record,omitempty"`

	Summary string `json:"summary,omitempty"`

	Model         string `json:"model,omitempty"`          // --model
	Effort        string `json:"effort,omitempty"`         // --effort
	Context       int    `json:"context,omitempty"`        // --autocompact, already held under ContextMax
	ContextMax    int    `json:"contextMax,omitempty"`     // the strictest ceiling any level set
	ResumeMax     int    `json:"resumeMax,omitempty"`      // past this a start is fresh, not a resume
	SubagentModel string `json:"subagentModel,omitempty"`  // CLAUDE_CODE_SUBAGENT_MODEL in the settings file's env
	Mode          string `json:"permissionMode,omitempty"` // --permission-mode
	// Allow and Deny are the settings file's permissions.allow and .deny.
	// Claude adds them to the person's own rules, and a deny wins.
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
	// Denies are Deny's rules with each one's why and line, for the hook's
	// refusal; the digest is of Deny.
	Denies []DenyRule `json:"-"`
	// MCP is the strict set: the one --mcp-config file with
	// --strict-mcp-config, every name in MCPDeny already taken out. Empty
	// is no servers at all; nil is unset, Claude's own servers.
	MCP []string `json:"mcp"`
	// MCPStrict false passes MCP beside Claude's own servers, without the
	// strict switch; nil and true are strict.
	MCPStrict *bool    `json:"mcpStrict,omitempty"`
	MCPDeny   []string `json:"mcpDeny"`
	AddDirs   []string `json:"addDirs"` // --add-dir, each
	Plugins   []string `json:"plugins"` // --plugin-dir, each, after skein's own
	// PluginsEnabled is plugins_enabled: the runtime's plugins the session
	// loads, every other known one written off. nil is unset, and left out
	// of the hash, so an agent that never set it keeps its config's hash;
	// empty turns every known one off.
	PluginsEnabled []string `json:"pluginsEnabled,omitzero"`
	// SkillsEnabled is skills_enabled: the config home's skills the session
	// lists, every other one written off. nil is unset and left out of the
	// hash; empty turns every one off.
	SkillsEnabled []string `json:"skillsEnabled,omitzero"`
	// ClaudeAISkills is claude_ai_skills: false turns off the skills the
	// account syncs for the session; nil is unset, the runtime's own, and
	// left out of the hash, so an agent that never set it keeps its
	// config's hash.
	ClaudeAISkills *bool `json:"claudeAiSkills,omitempty"`
	// Account is a config home's label or a cswap account, "" or auto for
	// cswap's choice.
	Account string `json:"account,omitempty"`
	// AccountResume lets a conversation follow the agent when skein moves it
	// to another account on its own; a move a person pins carries it anyway
	// Off is the default and is not written, so the config hash of
	// an agent that never set it does not move.
	AccountResume bool `json:"accountResume,omitempty"`
	// AccountDialog is account_dialog, "" where no level sets it, which
	// AccountDialogOr reads as DefaultAccountDialog. Unset is not written,
	// so the config hash of an agent that never set it does not move.
	AccountDialog string `json:"accountDialog,omitempty"`
	Priority      int    `json:"priority"`              // higher starts first
	IdleTimeout   string `json:"idleTimeout,omitempty"` // stand down once idle this long; never. The reconcile reads it
	// ParkAfter is how long it idles before it is parked to make room for a
	// start that waits: "" for DefaultParkAfter, never for not at all.
	ParkAfter string `json:"parkAfter,omitempty"`
	// IdleNoticeAfter is how long a lead idles at its prompt before its own
	// lead is told that its team stands down: "" or never tells no one.
	IdleNoticeAfter string `json:"idleNoticeAfter,omitempty"`
	// ContextWarn is the share of its context limit, in percent, at which
	// it and its lead are told to write the queue state down, and
	// ContextWindow how far back its context's rise is read: 0 and "" for
	// the defaults (WarnShare, RiseWindow).
	ContextWarn   int    `json:"contextWarn,omitempty"`
	ContextWindow string `json:"contextWindow,omitempty"`
	RemoteControl bool   `json:"remoteControl"` // --remote-control=
	StartPrompt   string `json:"startPrompt,omitempty"`
	// Chrome is Claude in Chrome: true --chrome, false --no-chrome, nil
	// unset, Claude's own default.
	Chrome *bool `json:"chrome,omitempty"`
	// Launcher is the launcher machine.toml names for this machine, else a
	// kind's or the agent's own file's, "" for the project's. LauncherOr says
	// which runs it.
	Launcher string `json:"launcher,omitempty"`
	// Start is auto or on-demand: the roster's line, else a kind's or the
	// agent's file, "" for auto. It says what plan does, not how the
	// session runs, so the hash leaves it out.
	Start string `json:"start,omitempty"`
	// Env is the session's environment variables, in the settings file's env:
	// every level's, the narrowest winning a name (Sources["env.NAME"]).
	Env map[string]string `json:"env,omitempty"`
	// Inbound is cross_session_inbound, crossSessionInbound in the settings
	// file: accept, hold or refuse, "" for Claude's own.
	Inbound string `json:"inbound,omitempty"`
	// AskMode is ask_mode, what a question to a person does in an
	// unattended state: formation.AskRecord or AskBlock, "" for the
	// state's own (formation.AskModeOf).
	AskMode string `json:"askMode,omitempty"`
	// MessageMax is how many messages to one receiver in MessageWindow, 0
	// for DefaultMessageMax (F6).
	MessageMax int `json:"messageMax,omitempty"`
	// MessageWindow is message_window, "10m", what MessageMax and
	// MessageCeiling count over; "" for DefaultMessageWindow.
	MessageWindow string `json:"messageWindow,omitempty"`
	// MessageCeiling is how many messages to one receiver in the window
	// before one is refused, 0 for DefaultMessageCeiling.
	MessageCeiling int `json:"messageCeiling,omitempty"`

	// Instructions are the Markdown files, general first: the brief
	// carries them.
	Instructions []Instruction `json:"instructions"`
	Limits       Limits        `json:"limits"`

	// Hash is the digest of everything above but the sources and notes,
	// the hash recorded at every start. Instructions count by contents,
	// not by path, so moving a file changes nothing.
	Hash string `json:"hash"`
	// Sources are where each set value came from, by key name.
	Sources map[string][]Source `json:"sources"`
	// Notes say what a merge did that the values alone don't: a context
	// held under its ceiling, a server a deny took out.
	Notes []string `json:"notes,omitempty"`
	// Unread are instruction files that could not be read: unread, never empty.
	Unread []string `json:"unread,omitempty"`
}

// An Instruction is one level's Markdown file.
type Instruction struct {
	Level  string `json:"level"`
	Path   string `json:"path"`   // as config show prints it
	File   string `json:"-"`      // on disk, for the brief to read
	Digest string `json:"digest"` // sha256 of its contents, "" when unread
	Bytes  int    `json:"bytes"`
}

// Limits are the project's ceilings over this agent, the strictest level's
// each.
type Limits struct {
	Cap      int  `json:"cap"`               // agents at once: the project's and the machine's, the lower
	KindMax  int  `json:"kindMax,omitempty"` // agents of this kind at once
	Worktree bool `json:"worktree,omitempty"`
}

// A Source is where one value was set.
type Source struct {
	Level string `json:"level"`
	File  string `json:"file"`
	Line  int    `json:"line"`
}

func (s Source) String() string {
	if s.Line == 0 {
		return s.File
	}
	return fmt.Sprintf("%s:%d", s.File, s.Line)
}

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
		return e.clone(), nil
	}
	if a, ok := t.Formation.Agent(name); ok {
		return t.remember(name, t.resolve(a.Name, a.Role, a.Summary, t.Formation.RuntimeOf(a.Runtime))), nil
	}
	if k := t.kinds[name]; k != nil {
		return t.remember(name, t.resolve("", name, "", t.Formation.RuntimeOf(""))), nil
	}
	msg := fmt.Sprintf("%s: %s is not an agent or a kind in %s", name, name, t.rosterShow())
	if s := suggest(name, append(t.Agents(), t.Kinds()...)); s != "" {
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

// builtin is skein's own defaults: Remote Control on. Every
// other key unset is Claude's own default, which skein does not restate.
func builtin() layer {
	return layer{keyRemote: {v: true, file: "skein's default", level: Builtin}}
}

func (t *Tree) resolve(agent, kind, summary, runtime string) Effective {
	e := Effective{
		Schema: Schema, Project: t.Formation.Project, Agent: agent, Kind: kind,
		Runtime: runtime, Skein: t.Formation.Skein, Sources: map[string][]Source{},
		Allow: []string{}, Deny: []string{}, MCPDeny: []string{}, AddDirs: []string{}, Plugins: []string{},
		Instructions: []Instruction{},
		Record:       t.Formation.Record,
	}
	got := map[string]any{}
	for _, def := range domainroster.Keys() {
		if def.Type == domainroster.TypeTable {
			continue
		}
		v, src, ok := merge(def, t.levels(agent, kind))
		if !ok {
			continue
		}
		got[def.Name] = v
		e.Sources[def.Name] = src
	}
	if src, ok := t.machineLauncher(); ok {
		got[keyLauncher], e.Sources[keyLauncher] = t.Formation.Launcher, []Source{src}
	}
	str := func(k string) string { s, _ := got[k].(string); return s }
	num := func(k string) int { n, _ := got[k].(int); return n }
	list := func(k string) []string {
		if l, ok := got[k].([]string); ok {
			return l
		}
		return []string{}
	}
	e.Model, e.Effort, e.SubagentModel, e.Mode = str(keyModel), str("effort"), str("subagent_model"), str(keyMode)
	e.Account, e.IdleTimeout, e.StartPrompt = str(keyAccount), str("idle_timeout"), str("start_prompt")
	e.Launcher, e.ParkAfter, e.IdleNoticeAfter = str(keyLauncher), str(keyParkAfter), str(keyIdleNotice)
	e.Inbound, e.MessageMax = str(keyInbound), num(keyMessageMax)
	e.MessageWindow, e.MessageCeiling = str(keyMessageWindow), num(keyMessageCeiling)
	e.AskMode = str(keyAskMode)
	e.ContextWarn, e.ContextWindow = num(keyContextWarn), str(keyContextWindow)
	e.Context, e.ContextMax, e.ResumeMax, e.Priority = num(keyContext), num(keyContextMax), num(keyResumeMax), num("priority")
	e.RemoteControl, _ = got[keyRemote].(bool)
	e.AccountResume, _ = got[keyAccountResume].(bool)
	e.AccountDialog = str(keyAccountDialog)
	if b, ok := got[keyChrome].(bool); ok {
		e.Chrome = &b
	}
	if b, ok := got[keyClaudeAISkills].(bool); ok {
		e.ClaudeAISkills = &b
	}
	if b, ok := got[keyMCPStrict].(bool); ok {
		e.MCPStrict = &b
	}
	e.Allow, e.Deny, e.MCPDeny, e.AddDirs, e.Plugins = list("allow"), list("deny"), list("mcp_deny"), list("add_dirs"), list(keyPlugins)
	if l, ok := got[keyMCP].([]string); ok {
		e.MCP = l
	}
	if l, ok := got[keyPluginsEnabled].([]string); ok {
		e.PluginsEnabled = l
	}
	if l, ok := got[keySkillsEnabled].([]string); ok {
		e.SkillsEnabled = l
	}
	e.Start = str(keyStart)
	if a, ok := t.Formation.Agent(agent); ok && t.rosterStart[agent] {
		e.Start = a.Start
		e.Sources[keyStart] = []Source{{Level: Agent.String(), File: t.rosterShow(), Line: formation.LineOf(t.project.lines, "agents."+agent+".start")}}
	}
	if summary == "" {
		summary = str(keySummary)
	} else {
		e.Sources[keySummary] = []Source{{Level: Agent.String(), File: t.rosterShow(), Line: formation.LineOf(t.project.lines, "agents."+agent)}}
	}
	e.Summary = summary
	e.Limits = Limits{KindMax: num(keyMax)}
	e.Limits.Worktree, _ = got[keyWorktree].(bool)
	e.Limits.Cap = t.Formation.Cap
	e.Sources["cap"] = []Source{{Level: Project.String(), File: t.rosterShow(), Line: formation.LineOf(t.project.lines, "cap")}}
	e.Sources["skein"] = []Source{{Level: Project.String(), File: t.rosterShow(), Line: formation.LineOf(t.project.lines, "skein")}}
	if l := formation.LineOf(t.project.lines, keyRuntime); l > 0 {
		e.Sources[keyRuntime] = []Source{{Level: Project.String(), File: t.rosterShow(), Line: l}}
	} else {
		e.Sources[keyRuntime] = []Source{{Level: Builtin.String(), File: "skein's default"}}
	}
	if c := t.machineCap(); c != nil && *c < e.Limits.Cap {
		e.Limits.Cap = *c
		e.Sources["cap"] = []Source{{Level: Machine.String(), File: t.machine.show, Line: formation.LineOf(t.machine.lines, "cap")}}
	}
	t.env(&e, t.levels(agent, kind))
	e.Denies = denyRules(t.levels(agent, kind))
	e.holdRenamed()
	t.hold(&e)
	t.instructions(&e)
	e.Hash = e.digest()
	return e
}

// env merges the levels' env tables by variable name, general first, so
// the narrowest level that sets a name wins it, and each name's source is
// the file and line of the level that won.
func (t *Tree) env(e *Effective, ls []layer) {
	for _, l := range ls {
		v, ok := l[keyEnv]
		if !ok {
			continue
		}
		m, _ := v.v.(map[string]string)
		for name, val := range m {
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
	return t.Machine.MachineCap()
}

// instructions are the Markdown files of each level that has one, general
// first, each read for its digest: once on a kept tree (digestOf).
func (t *Tree) instructions(e *Effective) {
	add := func(lv Level, show, path string) {
		in := Instruction{Level: lv.String(), Path: show, File: path}
		if d := t.digestOf(path); d.err != nil {
			e.Unread = append(e.Unread, show)
		} else {
			in.Digest, in.Bytes = d.sum, d.bytes
		}
		e.Instructions = append(e.Instructions, in)
	}
	if t.machineMD != "" {
		add(Machine, filepath.Join(filepath.Dir(t.machine.show), MachineMD), t.machineMD)
	}
	if t.projectMD != "" {
		add(Project, ProjectMD, t.projectMD)
	}
	if k := t.kinds[e.Kind]; k != nil {
		if k.md != "" {
			add(Kind, k.md, filepath.Join(t.dir, k.md))
		}
	}
	if e.Agent == "" {
		return
	}
	switch {
	case t.agentMD[e.Agent] != "":
		add(Agent, t.agentMD[e.Agent], filepath.Join(t.dir, t.agentMD[e.Agent]))
	case t.cards[e.Agent] != "":
		add(Agent, t.cards[e.Agent], filepath.Join(t.dir, t.cards[e.Agent]))
	}
}

// merge is def's value over the layers, general first, and where it came
// from. ok is false when no layer sets it.
func merge(def key, ls []layer) (any, []Source, bool) {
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
		case Scalar, Grant:
			out, src = owned(v.v), []Source{s}
		case Ceiling:
			if n, _ := out.(int); !set || v.num() < n {
				out, src = v.v, []Source{s}
			}
		case Deny, Accumulate:
			have, _ := out.([]string)
			add := slices.Clone(have)
			more, _ := v.v.([]string)
			for _, x := range more {
				if !slices.Contains(add, x) {
					add = append(add, x)
				}
			}
			out, src = add, append(src, s)
		case domainroster.Locked:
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

// owned is v as the caller's own: a list or a map copied, since the tree it
// came from is kept across commands (Kept) and read by each.
func owned(v any) any {
	switch x := v.(type) {
	case []string:
		return slices.Clone(x)
	case map[string]string:
		return stdmaps.Clone(x)
	}
	return v
}

// digest is the first 12 hex characters of the sha256 of e's canonical
// JSON, sources, notes, unread and paths left out.
func (e Effective) digest() string {
	c := e
	c.Hash, c.Sources, c.Notes, c.Unread, c.Start = "", nil, nil, nil, ""
	c.Instructions = make([]Instruction, len(e.Instructions))
	for i, in := range e.Instructions {
		c.Instructions[i] = Instruction{Digest: in.Digest}
	}
	b, err := marshal(c)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12]
}

// WarnShare is the share of its context limit, in percent, at which the
// agent and its lead are told: its own, else DefaultContextWarn.
func (e Effective) WarnShare() int { return cmp.Or(e.ContextWarn, DefaultContextWarn) }

// RiseWindow is how far back its context's rise is read: its own, else
// DefaultContextWindow.
func (e Effective) RiseWindow() time.Duration {
	if d, err := time.ParseDuration(e.ContextWindow); err == nil && d > 0 {
		return d
	}
	return DefaultContextWindow
}

// Strict is whether the agent's MCP set is the only one it gets: an mcp
// list, and mcp_strict not false.
func (e Effective) Strict() bool { return e.MCP != nil && (e.MCPStrict == nil || *e.MCPStrict) }

// LauncherOr is the launcher e runs on: its own, or project's when it
// names none.
func (e Effective) LauncherOr(project string) string {
	if e.Launcher != "" {
		return e.Launcher
	}
	return project
}

// MessageLimit is MessageMax, or DefaultMessageMax when unset.
func (e Effective) MessageLimit() int {
	if e.MessageMax > 0 {
		return e.MessageMax
	}
	return DefaultMessageMax
}

// MessageSpan is MessageWindow, or DefaultMessageWindow when unset or not a
// time (check refuses that).
func (e Effective) MessageSpan() time.Duration {
	if d, err := time.ParseDuration(e.MessageWindow); err == nil && d > 0 {
		return d
	}
	return DefaultMessageWindow
}

// MessageStop is MessageCeiling, or DefaultMessageCeiling when unset, and
// never below MessageLimit: the digest holds what is past the limit, up to
// the ceiling.
func (e Effective) MessageStop() int {
	c := e.MessageCeiling
	if c <= 0 {
		c = DefaultMessageCeiling
	}
	return max(c, e.MessageLimit())
}

// Thousands is n with commas, as a person reads a token count.
func Thousands(n int) string {
	s := fmt.Sprint(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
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

// AccountDialogOr is e's account_dialog, DefaultAccountDialog where no level
// sets it.
func (e Effective) AccountDialogOr() string {
	if e.AccountDialog == "" {
		return DefaultAccountDialog
	}
	return e.AccountDialog
}
