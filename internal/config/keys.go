// Package config holds an agent's settings in four
// files, one per context, resolved into one effective config, with the file
// and line each value came from.
//
//	machine.toml  [defaults]   this machine's limits and denies (XDG config dir)
//	skein.toml    [defaults]   the project's: every agent in it
//	kinds/<kind>.toml          one kind of agent
//	agents/<name>.toml         one agent's exceptions
//
// Beside each sits an optional Markdown file of instructions: machine.md,
// skein.md, kinds/<kind>.md, agents/<name>.md. It reads and changes nothing.
package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/nearest"
)

// Level is where a value is set, from the most general to the most
// specific. A higher level wins a scalar.
type Level int

// The levels, in the order a merge reads them.
const (
	Builtin Level = iota
	Machine
	Project
	Kind
	Agent
)

func (l Level) String() string {
	return [...]string{"default", "machine", "project", "kind", "agent"}[l]
}

// Class is how a key merges across the levels.
type Class int

const (
	// Scalar is a value the most specific level that sets it wins.
	Scalar Class = iota
	// Ceiling is a limit: the strictest (lowest) value of every level
	// wins, and no level can loosen it.
	Ceiling
	// Grant is a list the most specific level replaces whole.
	Grant
	// Deny is a list every level adds to.
	Deny
	// Accumulate is a list each level appends to, general first.
	Accumulate
)

// typ is what TOML type a key takes.
type typ int

const (
	tString typ = iota
	tInt
	tBool
	tList
	// tTable is a table of strings, like env: the levels merge it by name.
	tTable
)

// A key is one setting: its class, its type, the levels that may set it, and
// what makes a value wrong.
type key struct {
	name   string
	class  Class
	typ    typ
	levels []Level
	check  func(v any) string
}

// The levels a key may sit at. A machine sets limits and denies only: what
// model a project runs is its own, not the box's.
var (
	pka   = []Level{Project, Kind, Agent}
	mpka  = []Level{Machine, Project, Kind, Agent}
	kOnly = []Level{Kind}
	ka    = []Level{Kind, Agent}
)

// Efforts are the values --effort takes (`claude --help`, 2.1.304).
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// Modes are the permission modes skein passes (`claude --help`, 2.1.304;
// sub-agents, permissionMode). bypassPermissions is one a
// project may choose.
var Modes = []string{"default", "manual", "acceptEdits", "plan", "dontAsk", "auto", "bypassPermissions"}

// The context range Claude takes for --autocompact (`claude --help`:
// "100k–1M tokens").
const (
	MinContext = 100_000
	MaxContext = 1_000_000
)

// MaxLine is the longest string a TOML value should hold: one line. Longer
// is instructions, and instructions are Markdown beside the file.
const MaxLine = 200

var label = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// The key names more than one file reads.
const (
	keyModel          = "model"
	keyEffort         = "effort"
	keyMode           = "permission_mode"
	keyAllow          = "allow"
	keyIdle           = "idle_timeout"
	keyParkAfter      = "park_after"
	keyIdleNotice     = "idle_notice_after"
	keyResumeMax      = "resume_max"
	keyContext        = "context"
	keyContextMax     = "context_max"
	keyContextWarn    = "context_warn"
	keyContextWindow  = "context_window"
	keyMCP            = "mcp"
	keyRemote         = "remote_control"
	keyStartPrompt    = "start_prompt"
	keyMax            = "max"
	keyWorktree       = "worktree"
	keySummary        = "summary"
	keyKind           = "kind"
	keyRuntime        = "runtime"
	keyInbound        = "cross_session_inbound"
	keyMessageMax     = "message_max"
	keyMessageWindow  = "message_window"
	keyMessageCeiling = "message_ceiling"
	keyLauncher       = "launcher"
	keyStart          = "start"
	keyAskMode        = "ask_mode"
	keyAccount        = "account"
	keyAccountResume  = "account_resume"
	keyAccountDialog  = "account_dialog"
	keyChrome         = "chrome"
	keyPlugins        = "plugins"
	keyPluginsEnabled = "plugins_enabled"
	keySkillsEnabled  = "skills_enabled"
	keyClaudeAISkills = "claude_ai_skills"
	keyMCPStrict      = "mcp_strict"
	keyEnv            = "env"
	// keyBudget is a kind file's budget = { per_run, per_item }: read past
	// by the key table, and read whole in the application layer (app/usage).
	keyBudget = "budget"
)

// Inbounds are cross_session_inbound's values, Claude's crossSessionInbound
// as it takes them (settings-reference): accept delivers, hold shows a
// notice, refuse drops. Unset is Claude's own, decided per message from the
// two sessions' permission-mode classes.
var Inbounds = []string{"accept", "hold", "refuse"}

// account_dialog's values: what a start does where the account it runs on
// is not the one that wrote the session it would resume, which the runtime meets
// with a dialog asking whether to resume another account's session.
// AccountDialogFresh avoids the dialog by starting fresh with the brief;
// AccountDialogResume resumes the conversation with the runtime's own switch
// that keeps the dialog shut, which the runtime's adapter names;
// AccountDialogReport resumes into it, and the agent's lead is
// told as the session starts, naming the agent and its kind.
const (
	AccountDialogFresh  = "fresh"
	AccountDialogResume = "resume"
	AccountDialogReport = "report"
)

// AccountDialogs are account_dialog's values, and DefaultAccountDialog the
// one a start takes where no level sets it: the one place it is defined.
func AccountDialogs() []string {
	return []string{AccountDialogFresh, AccountDialogResume, AccountDialogReport}
}

// DefaultAccountDialog avoids the dialog by starting fresh.
const DefaultAccountDialog = AccountDialogFresh

// renamed are keys skein once read under another name: the old name is
// told the new one, not "not a key skein knows".
var renamed = map[string]string{"inbound": keyInbound}

// DefaultMessageWindow is the window message_max and message_ceiling count
// over when no level sets message_window.
const DefaultMessageWindow = 10 * time.Minute

// DefaultMessageMax is F6's limit when no level sets one: past it, in the
// window, a message to one receiver joins a digest the inbox delivers.
const DefaultMessageMax = 6

// DefaultMessageCeiling is where a sender is refused outright when no level
// sets message_ceiling: the 31st message to one receiver in the window, so a
// loop still stops.
const DefaultMessageCeiling = 30

// keys is every setting, in the order config show prints them.
var keys = []key{
	{name: keyModel, typ: tString, levels: pka},
	{name: keyEffort, typ: tString, levels: pka, check: oneOf(Efforts)},
	{name: keyContext, typ: tInt, levels: pka, check: contextRange},
	{name: keyContextMax, class: Ceiling, typ: tInt, levels: mpka, check: contextRange},
	{name: keyResumeMax, typ: tInt, levels: pka, check: positive},
	{name: "subagent_model", typ: tString, levels: pka},
	{name: keyMode, typ: tString, levels: pka, check: oneOf(Modes)},
	{name: keyAllow, class: Grant, typ: tList, levels: pka},
	{name: "deny", class: Deny, typ: tList, levels: mpka},
	{name: keyMCP, class: Grant, typ: tList, levels: pka},
	// mcp_strict = false passes the mcp file without the strict switch, so
	// Claude's own servers load beside it. Claude in Chrome is not one that
	// needs it: chrome = true loads its tools under the strict switch too,
	// measured. Unset or true is strict.
	{name: keyMCPStrict, typ: tBool, levels: pka},
	{name: "mcp_deny", class: Deny, typ: tList, levels: mpka},
	{name: "add_dirs", class: Grant, typ: tList, levels: pka},
	{name: keyPlugins, class: Accumulate, typ: tList, levels: pka},
	// The runtime's plugins a session loads, by id (name@marketplace): an
	// allow-list, the narrowest level that sets it winning, never a deny
	// list. Each named one is written on and every other one the runtime
	// knows off; [] turns every known one off, and unset leaves the home's
	// own (G-528).
	{name: keyPluginsEnabled, typ: tList, levels: pka, check: pluginIDs},
	// The skills of the config home a session lists, an allow-list as
	// plugins_enabled is: each named one on, every other one the home holds
	// off; [] turns them all off, and unset leaves the home's own (#136).
	{name: keySkillsEnabled, typ: tList, levels: pka, check: skillNames},
	// The skills the account syncs to every session: false turns them off,
	// through the runtime's own switch, and unset leaves the runtime's own.
	// The runtime honours false only, so true writes nothing either (G-528).
	{name: keyClaudeAISkills, typ: tBool, levels: pka},
	{name: keyAccount, typ: tString, levels: pka, check: account},
	// A conversation crosses accounts only where this is on: off, a
	// start whose home changed is a fresh one.
	{name: keyAccountResume, typ: tBool, levels: pka},
	// What a start does where its account is not the one that wrote the
	// session it would resume: fresh (DefaultAccountDialog) or report.
	{name: keyAccountDialog, typ: tString, levels: pka, check: oneOf(AccountDialogs())},
	{name: "priority", typ: tInt, levels: pka},
	{name: keyIdle, typ: tString, levels: pka, check: duration},
	// How long an agent idles at its prompt before it is parked for a start
	// that waits on room: default DefaultParkAfter.
	{name: keyParkAfter, typ: tString, levels: pka, check: duration},
	// How long a lead idles at its prompt, while its team stands down,
	// before the agent it reports to is told. Unset or never tells
	// no one: the roster opts in.
	{name: keyIdleNotice, typ: tString, levels: pka, check: duration},
	// The share of its context limit, in percent, at which an agent and its
	// lead are told, once each climb, to write the queue state down before
	// compaction: DefaultContextWarn unset.
	{name: keyContextWarn, typ: tInt, levels: pka, check: warnShare},
	// How far back status reads an agent's replies for its context's rise:
	// DefaultContextWindow unset.
	{name: keyContextWindow, typ: tString, levels: pka, check: riseWindow},
	{name: keyRemote, typ: tBool, levels: pka},
	{name: keyStartPrompt, typ: tString, levels: pka},
	// Claude in Chrome: true passes --chrome, false --no-chrome, and unset
	// passes neither, Claude's own default.
	{name: keyChrome, typ: tBool, levels: pka},
	// The launcher an agent or a kind runs on, when it is not the project's
	// own: one project can mix tmux and Superset.
	{name: keyLauncher, typ: tString, levels: ka, check: launcherOf},
	// Whether plan starts an agent or only skein start and a note do: a
	// kind of agents that wait for work sets it once, and the roster's own
	// line for an agent wins over its kind's.
	{name: keyStart, typ: tString, levels: ka, check: oneOf(formation.Starts)},
	// What a question to a person does in an unattended state, for an
	// agent or a kind: record (go on) or block, over the state's ask_mode.
	{name: keyAskMode, typ: tString, levels: ka, check: oneOf(formation.AskModes())},
	// Message hygiene: what Claude does with
	// cross-session messages, and how many one agent may send one receiver
	// in message_window: up to message_max go as sent, the rest up to
	// message_ceiling join one digest in the receiver's inbox, and past the
	// ceiling a message is refused.
	{name: keyInbound, typ: tString, levels: pka, check: oneOf(Inbounds)},
	{name: keyMessageMax, class: Ceiling, typ: tInt, levels: mpka, check: positive},
	{name: keyMessageWindow, typ: tString, levels: mpka, check: window},
	{name: keyMessageCeiling, class: Ceiling, typ: tInt, levels: mpka, check: positive},
	// Environment variables for the session, in the settings file's env: a
	// table, merged by variable name, the narrowest level that sets a name
	// winning it. Claude applies the settings file's env over what the
	// session inherited, Bash tool included.
	{name: keyEnv, typ: tTable, levels: mpka, check: envNames},
	// A kind's own: how many run at once, and a throwaway's life (001).
	{name: keyMax, class: Ceiling, typ: tInt, levels: kOnly, check: positive},
	{name: keyWorktree, typ: tBool, levels: kOnly},
	{name: keySummary, typ: tString, levels: kOnly, check: oneLine},
}

// CheckSetting is why value is not right for the setting name in an agent's
// own file (agents/<name>.toml), "" when it is: the table check reads, so
// what a command writes there is what check takes. value is a string or an
// int64, as TOML decodes them.
func CheckSetting(name string, value any) string {
	def, ok := keyNamed(name)
	if !ok || !slices.Contains(def.levels, Agent) {
		return "is not a setting an agent's own file takes"
	}
	v, why := convert(def, value)
	if why == "" && def.check != nil {
		why = def.check(v)
	}
	return why
}

func keyNamed(name string) (key, bool) {
	i := slices.IndexFunc(keys, func(k key) bool { return k.name == name })
	if i < 0 {
		return key{}, false
	}
	return keys[i], true
}

// rosterKeys are what skein.toml's roster says about an agent, never a
// setting: an agents/<name>.toml that sets one is told where it goes.
var rosterKeys = []string{"name", keyKind, "role", "team", "reports_to", keyStart, "repo", keyWorktree, "dir", keySummary, "card", keyRuntime}

func oneOf(vals []string) func(any) string {
	return func(v any) string {
		if s, _ := v.(string); !slices.Contains(vals, s) {
			return fmt.Sprintf("%q is not one of %s", s, strings.Join(vals, ", "))
		}
		return ""
	}
}

// launcherOf is why v is not a launcher a kind or an agent may name: ssh
// is the machine's to choose, in machine.toml (#4422), and any other is one
// of the roster's.
func launcherOf(v any) string {
	if s, ok := v.(string); ok && s == formation.SSH {
		return formation.SSHIsTheMachines()
	}
	return oneOf(formation.Launchers())(v)
}

// envName is a variable name a shell takes.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envNames holds env to names a shell takes, and leaves out the ones skein
// sets itself: SKEIN_* and the subagent model, which has its own key.
// pluginID is a plugin's id as the runtime's settings name one:
// name@marketplace.
var pluginID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9._-]*$`)

// pluginIDs is why a plugins_enabled list is not ids, "" when it is.
func pluginIDs(v any) string {
	ids, ok := v.([]string)
	if !ok {
		return "is a list of strings"
	}
	for _, id := range ids {
		if !pluginID.MatchString(id) {
			return fmt.Sprintf("%q is not a plugin's id: name@marketplace, as enabledPlugins names it", id)
		}
	}
	return ""
}

// skillNames is why a skills_enabled list is not skill names, "" when it is.
func skillNames(v any) string {
	names, ok := v.([]string)
	if !ok {
		return "is a list of strings"
	}
	for _, n := range names {
		if strings.TrimSpace(n) == "" || strings.ContainsAny(n, "/\\") {
			return fmt.Sprintf("%q is not a skill's name, as its SKILL.md names it", n)
		}
	}
	return ""
}

func envNames(v any) string {
	m, _ := v.(map[string]string)
	for _, name := range sortedKeys(m) {
		switch {
		case !envName.MatchString(name):
			return fmt.Sprintf("%q is not a variable name (letters, digits and _, not first a digit)", name)
		case strings.HasPrefix(name, "SKEIN_"):
			return name + " is skein's own: SKEIN_* names are set by skein for each session"
		case name == "CLAUDE_CODE_SUBAGENT_MODEL":
			return name + " is subagent_model's: set that key"
		case strings.ContainsAny(m[name], "\x00\n\r"):
			return name + " holds a line break or a NUL, which no variable does"
		}
	}
	return ""
}

func contextRange(v any) string {
	n, _ := v.(int)
	if n < MinContext || n > MaxContext {
		return fmt.Sprintf("%d is outside %d to %d, which Claude takes, so Claude would ignore it", n, MinContext, MaxContext)
	}
	return ""
}

// The context warning's share and the rise's window: their defaults, and
// the range check takes.
const (
	DefaultContextWarn   = 80
	MinContextWarn       = 50
	MaxContextWarn       = 95
	DefaultContextWindow = 30 * time.Minute
	MinContextWindow     = 5 * time.Minute
	MaxContextWindow     = 2 * time.Hour
)

func warnShare(v any) string {
	if n, ok := v.(int); !ok || n < MinContextWarn || n > MaxContextWarn {
		return fmt.Sprintf("%d is outside %d to %d, a share of the context limit in percent", n, MinContextWarn, MaxContextWarn)
	}
	return ""
}

func riseWindow(v any) string {
	s, ok := v.(string)
	if d, err := time.ParseDuration(s); !ok || err != nil || d < MinContextWindow || d > MaxContextWindow {
		return fmt.Sprintf("%q is not a time from %s to %s, like 30m", s, MinContextWindow, MaxContextWindow)
	}
	return ""
}

func positive(v any) string {
	if n, _ := v.(int); n < 1 {
		return fmt.Sprintf("%d is not at least 1", n)
	}
	return ""
}

func account(v any) string {
	if s, _ := v.(string); !label.MatchString(s) {
		return fmt.Sprintf("%q is not auto or a home's label (a-z, 0-9, - and _): never a path or an email (R7)", s)
	}
	return ""
}

func duration(v any) string {
	s, _ := v.(string)
	if s == "never" {
		return ""
	}
	if d, err := time.ParseDuration(s); err != nil || d <= 0 {
		return fmt.Sprintf("%q is not a time like 30m or 2h, or never", s)
	}
	return ""
}

// window is a time like 10m, never 0 or never: a count over no window is no
// count.
func window(v any) string {
	s, ok := v.(string)
	if d, err := time.ParseDuration(s); !ok || err != nil || d <= 0 {
		return fmt.Sprintf("%q is not a time like 10m or 1h", s)
	}
	return ""
}

func durationOrZero(v any) string {
	if s, _ := v.(string); s == "0" {
		return ""
	}
	return duration(v)
}

func oneLine(v any) string {
	s, _ := v.(string)
	switch {
	case strings.ContainsAny(s, "\n\r"):
		return "is one line, and this one breaks"
	case len([]rune(s)) > MaxLine:
		return fmt.Sprintf("is %d characters, and one line is at most %d", len([]rune(s)), MaxLine)
	}
	return ""
}

// Nearest is the known name closest to got, "" when none is close, as
// every "Did you mean" of skein's says it.
func Nearest(got string, known []string) string { return nearest.Name(got, known) }

func suggest(got string, known []string) string { return nearest.Name(got, known) }
