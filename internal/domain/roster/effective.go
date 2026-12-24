package roster

// One agent's effective config, every level merged: its values, its digest
// and what each unset one reads as.

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// EffectiveSchema is the effective config's shape, in config show --json and in
// each stored config/<hash>.json. A field removed or retyped raises it.
const EffectiveSchema = 1

// ConfigEnv carries the hash of a session's config into it, in the settings
// file's env, so the binding records it at SessionStart.
const ConfigEnv = "SKEIN_CONFIG"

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
	Record *Record `json:"record,omitempty"`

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
	// unattended state: AskRecord or AskBlock, "" for the
	// state's own (AskModeOf).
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
	Instructions []InstructionFile `json:"instructions"`
	Limits       Limits            `json:"limits"`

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

// An InstructionFile is one level's Markdown file.
type InstructionFile struct {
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

// A DenyRule is one of an agent's deny rules and where it is written: the
// first level that writes it, general first, and the narrowest why.
type DenyRule struct {
	Rule, Why, File string
	Line            int
	// Written is the rule as the file has it, where Rule is the same deny
	// under a command's 0.6 name (holdRenamed), "" where Rule is written.
	Written string
}

// Digested is the first 12 hex characters of the sha256 of e's canonical
// JSON, sources, notes, unread and paths left out.
func (e Effective) Digested() string {
	c := e
	c.Hash, c.Sources, c.Notes, c.Unread, c.Start = "", nil, nil, nil, ""
	c.Instructions = make([]InstructionFile, len(e.Instructions))
	for i, in := range e.Instructions {
		c.Instructions[i] = InstructionFile{Digest: in.Digest}
	}
	b, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12]
}

// DiffKey holds all Diff reads of e: its hash, and of what Digested leaves out
// how it starts and each instruction's level and path. Two configs with one key
// differ from a third in the same fields. A config with no hash has a key that
// says too little.
func (e Effective) DiffKey() []string {
	key := []string{e.Hash, e.Start}
	for _, in := range e.Instructions {
		key = append(key, in.Level, in.Path)
	}
	return key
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

// AccountDialogOr is e's account_dialog, DefaultAccountDialog where no level
// sets it.
func (e Effective) AccountDialogOr() string {
	if e.AccountDialog == "" {
		return DefaultAccountDialog
	}
	return e.AccountDialog
}

// Clone is e with every list, table and pointer of its own, so a caller
// that changes what it was handed changes nothing another holds. Record is
// the roster's own, shared as every Resolve has always handed it.
func (e Effective) Clone() Effective {
	c := e
	c.Allow, c.Deny, c.MCP, c.MCPDeny = slices.Clone(e.Allow), slices.Clone(e.Deny), slices.Clone(e.MCP), slices.Clone(e.MCPDeny)
	c.AddDirs, c.Plugins = slices.Clone(e.AddDirs), slices.Clone(e.Plugins)
	c.PluginsEnabled, c.SkillsEnabled = slices.Clone(e.PluginsEnabled), slices.Clone(e.SkillsEnabled)
	c.Denies, c.Instructions = slices.Clone(e.Denies), slices.Clone(e.Instructions)
	c.Notes, c.Unread = slices.Clone(e.Notes), slices.Clone(e.Unread)
	c.Env = maps.Clone(e.Env)
	if e.Sources != nil {
		c.Sources = make(map[string][]Source, len(e.Sources))
		for k, v := range e.Sources {
			c.Sources[k] = slices.Clone(v)
		}
	}
	c.MCPStrict, c.Chrome, c.ClaudeAISkills = clonePtr(e.MCPStrict), clonePtr(e.Chrome), clonePtr(e.ClaudeAISkills)
	return c
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Encode is e's JSON, as a start keeps it.
func (e Effective) Encode() ([]byte, error) { return json.Marshal(e) }

// DecodeEffective is the config b holds, kept under hash. One of another
// schema is refused.
func DecodeEffective(hash string, b []byte) (Effective, error) {
	var e Effective
	if err := json.Unmarshal(b, &e); err != nil {
		return Effective{}, fmt.Errorf("config %s: %w", hash, err)
	}
	if e.Schema != EffectiveSchema {
		return Effective{}, fmt.Errorf("config %s is schema %d, and this build reads %d", hash, e.Schema, EffectiveSchema)
	}
	return e, nil
}
