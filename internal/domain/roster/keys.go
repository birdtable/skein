package roster

// The key table: every setting an agent, a kind, the fleet or a machine may
// set, how it merges across the levels, and what makes a value wrong.

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/roster/internal/classes"
)

// Level is where a value is set, from the most general to the most
// specific. A higher level wins a scalar.
type Level int

// The levels, in the order a merge reads them.
const (
	LevelBuiltin Level = iota
	LevelMachine
	LevelProject
	LevelKind
	LevelAgent
)

func (l Level) String() string {
	return [...]string{"default", "machine", "project", "kind", "agent"}[l]
}

// Class is how a key merges across the levels.
type Class = classes.Class

// The classes, as the table names them. No key is Locked today.
const (
	Override   = classes.Override
	Strictest  = classes.Strictest
	Grant      = classes.Grant
	Deny       = classes.Deny
	Accumulate = classes.Accumulate
	Locked     = classes.Locked
)

// KeyType is what TOML type a key takes.
type KeyType int

// The types a key takes.
const (
	TypeString KeyType = iota
	TypeInt
	TypeBool
	TypeList
	// TypeTable is a table of strings, like env: the levels merge it by name.
	TypeTable
)

func (t KeyType) String() string {
	return [...]string{"string", "int", "bool", "list", "table"}[t]
}

// A Key is one setting: its class, its type, the levels that may set it, and
// what makes a value wrong.
type Key struct {
	Name   string
	Class  Class
	Type   KeyType
	Levels []Level
	oneOf  []string // the values a string takes, none where any will do
	check  func(v any) string
}

// The levels a key may sit at. A machine sets limits and denies only: what
// model a project runs is its own, not the box's.
func pka() []Level   { return []Level{LevelProject, LevelKind, LevelAgent} }
func mpka() []Level  { return append([]Level{LevelMachine}, pka()...) }
func kOnly() []Level { return []Level{LevelKind} }
func ka() []Level    { return []Level{LevelKind, LevelAgent} }

// Efforts are the values --effort takes (`claude --help`, 2.1.304).
func Efforts() []string { return []string{"low", "medium", "high", "xhigh", "max"} }

// Modes are the permission modes skein passes (`claude --help`, 2.1.304;
// sub-agents, permissionMode). bypassPermissions is one a
// project may choose.
func Modes() []string {
	return []string{"default", "manual", "acceptEdits", "plan", "dontAsk", "auto", "bypassPermissions"}
}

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
func Inbounds() []string { return []string{"accept", "hold", "refuse"} }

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

// RenamedKey is the name a key skein once read under the name old has now,
// "" for none: the old name is told the new one, not "not a key skein knows".
func RenamedKey(old string) string {
	if old == "inbound" {
		return keyInbound
	}
	return ""
}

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
var keys = []Key{ //nolint:gochecknoglobals // the one table, built once: every resolve reads it, and Keys hands out a copy
	{Name: keyModel, Type: TypeString, Levels: pka()},
	{Name: keyEffort, Type: TypeString, Levels: pka(), oneOf: Efforts()},
	{Name: keyContext, Type: TypeInt, Levels: pka(), check: typed(contextRange)},
	{Name: keyContextMax, Class: Strictest, Type: TypeInt, Levels: mpka(), check: typed(contextRange)},
	{Name: keyResumeMax, Type: TypeInt, Levels: pka(), check: typed(positive)},
	{Name: "subagent_model", Type: TypeString, Levels: pka()},
	{Name: keyMode, Type: TypeString, Levels: pka(), oneOf: Modes()},
	{Name: keyAllow, Class: Grant, Type: TypeList, Levels: pka()},
	{Name: "deny", Class: Deny, Type: TypeList, Levels: mpka()},
	{Name: keyMCP, Class: Grant, Type: TypeList, Levels: pka()},
	// mcp_strict = false passes the mcp file without the strict switch, so
	// Claude's own servers load beside it. Claude in Chrome is not one that
	// needs it: chrome = true loads its tools under the strict switch too,
	// measured. Unset or true is strict.
	{Name: keyMCPStrict, Type: TypeBool, Levels: pka()},
	{Name: "mcp_deny", Class: Deny, Type: TypeList, Levels: mpka()},
	{Name: "add_dirs", Class: Grant, Type: TypeList, Levels: pka()},
	{Name: keyPlugins, Class: Accumulate, Type: TypeList, Levels: pka()},
	// The runtime's plugins a session loads, by id (name@marketplace): an
	// allow-list, the narrowest level that sets it winning, never a deny
	// list. Each named one is written on and every other one the runtime
	// knows off; [] turns every known one off, and unset leaves the home's
	// own.
	{Name: keyPluginsEnabled, Type: TypeList, Levels: pka(), check: typed(pluginIDs)},
	// The skills of the config home a session lists, an allow-list as
	// plugins_enabled is: each named one on, every other one the home holds
	// off; [] turns them all off, and unset leaves the home's own (#136).
	{Name: keySkillsEnabled, Type: TypeList, Levels: pka(), check: typed(skillNames)},
	// The skills the account syncs to every session: false turns them off,
	// through the runtime's own switch, and unset leaves the runtime's own.
	// The runtime honours false only, so true writes nothing either.
	{Name: keyClaudeAISkills, Type: TypeBool, Levels: pka()},
	{Name: keyAccount, Type: TypeString, Levels: pka(), check: typed(account)},
	// A conversation crosses accounts only where this is on: off, a
	// start whose home changed is a fresh one.
	{Name: keyAccountResume, Type: TypeBool, Levels: pka()},
	// What a start does where its account is not the one that wrote the
	// session it would resume: fresh (DefaultAccountDialog) or report.
	{Name: keyAccountDialog, Type: TypeString, Levels: pka(), oneOf: AccountDialogs()},
	{Name: "priority", Type: TypeInt, Levels: pka()},
	{Name: keyIdle, Type: TypeString, Levels: pka(), check: typed(duration)},
	// How long an agent idles at its prompt before it is parked for a start
	// that waits on room: default DefaultParkAfter.
	{Name: keyParkAfter, Type: TypeString, Levels: pka(), check: typed(duration)},
	// How long a lead idles at its prompt, while its team stands down,
	// before the agent it reports to is told. Unset or never tells
	// no one: the roster opts in.
	{Name: keyIdleNotice, Type: TypeString, Levels: pka(), check: typed(duration)},
	// The share of its context limit, in percent, at which an agent and its
	// lead are told, once each climb, to write the queue state down before
	// compaction: DefaultContextWarn unset.
	{Name: keyContextWarn, Type: TypeInt, Levels: pka(), check: typed(warnShare)},
	// How far back status reads an agent's replies for its context's rise:
	// DefaultContextWindow unset.
	{Name: keyContextWindow, Type: TypeString, Levels: pka(), check: typed(riseWindow)},
	{Name: keyRemote, Type: TypeBool, Levels: pka()},
	{Name: keyStartPrompt, Type: TypeString, Levels: pka()},
	// Claude in Chrome: true passes --chrome, false --no-chrome, and unset
	// passes neither, Claude's own default.
	{Name: keyChrome, Type: TypeBool, Levels: pka()},
	// The launcher an agent or a kind runs on, when it is not the project's
	// own: one project can mix tmux and Superset.
	{Name: keyLauncher, Type: TypeString, Levels: ka(), check: typed(launcherOf)},
	// Whether plan starts an agent or only skein start and a note do: a
	// kind of agents that wait for work sets it once, and the roster's own
	// line for an agent wins over its kind's.
	{Name: keyStart, Type: TypeString, Levels: ka(), oneOf: Starts},
	// What a question to a person does in an unattended state, for an
	// agent or a kind: record (go on) or block, over the state's ask_mode.
	{Name: keyAskMode, Type: TypeString, Levels: ka(), oneOf: AskModes()},
	// Message hygiene: what Claude does with
	// cross-session messages, and how many one agent may send one receiver
	// in message_window: up to message_max go as sent, the rest up to
	// message_ceiling join one digest in the receiver's inbox, and past the
	// ceiling a message is refused.
	{Name: keyInbound, Type: TypeString, Levels: pka(), oneOf: Inbounds()},
	{Name: keyMessageMax, Class: Strictest, Type: TypeInt, Levels: mpka(), check: typed(positive)},
	{Name: keyMessageWindow, Type: TypeString, Levels: mpka(), check: typed(window)},
	{Name: keyMessageCeiling, Class: Strictest, Type: TypeInt, Levels: mpka(), check: typed(positive)},
	// Environment variables for the session, in the settings file's env: a
	// table, merged by variable name, the narrowest level that sets a name
	// winning it. Claude applies the settings file's env over what the
	// session inherited, Bash tool included.
	{Name: keyEnv, Type: TypeTable, Levels: mpka(), check: typed(envNames)},
	// A kind's own: how many run at once, and a throwaway's life (001).
	{Name: keyMax, Class: Strictest, Type: TypeInt, Levels: kOnly(), check: typed(positive)},
	{Name: keyWorktree, Type: TypeBool, Levels: kOnly()},
	{Name: keySummary, Type: TypeString, Levels: kOnly(), check: typed(oneLine)},
}

// CheckSetting is why value is not right for the setting name in an agent's
// own file (agents/<name>.toml), "" when it is: the table check reads, so
// what a command writes there is what check takes. value is a string or an
// int64, as TOML decodes them.
func CheckSetting(name string, value any) string {
	def, ok := keyNamed(name)
	if !ok || !slices.Contains(def.Levels, LevelAgent) {
		return "is not a setting an agent's own file takes"
	}
	_, why := def.Value(value)
	return why
}

// Keys is every setting, in the order config show prints them.
func Keys() []Key { return slices.Clone(keys) }

// keyNamed is the setting called name, and false where there is none.
func keyNamed(name string) (Key, bool) {
	i := slices.IndexFunc(keys, func(k Key) bool { return k.Name == name })
	if i < 0 {
		return Key{}, false
	}
	return keys[i], true
}

// KindOnly is whether k is a kind's alone, which no other level sets.
func (k Key) KindOnly() bool { return slices.Equal(k.Levels, kOnly()) }

// Value is v, as TOML decodes it, as k's type and checked, or why it is
// wrong: TOML's int64 as int, an array as []string.
func (k Key) Value(v any) (any, string) {
	out, why := k.convert(v)
	if why == "" && len(k.oneOf) > 0 {
		why = typed(among(k.oneOf))(out)
	}
	if why == "" && k.check != nil {
		why = k.check(out)
	}
	return out, why
}

// EntryKeys are what skein.toml's roster says about an agent, never a
// setting: an agents/<name>.toml that sets one is told where it goes.
func EntryKeys() []string {
	return []string{"name", keyKind, "role", "team", "reports_to", keyStart, "repo", keyWorktree, "dir", keySummary, "card", keyRuntime}
}

// typed is check on a value of T, the type its key's Value converts to.
func typed[T any](check func(T) string) func(any) string {
	return func(v any) string {
		x, ok := v.(T)
		if !ok {
			return fmt.Sprintf("is a %T, and its check reads a %T", v, x)
		}
		return check(x)
	}
}

func among(vals []string) func(string) string {
	return func(s string) string {
		if !slices.Contains(vals, s) {
			return fmt.Sprintf("%q is not one of %s", s, strings.Join(vals, ", "))
		}
		return ""
	}
}

// launcherOf is why s is not a launcher a kind or an agent may name: ssh
// is the machine's to choose, in machine.toml, and any other is one
// of the roster's.
func launcherOf(s string) string {
	if s == SSH {
		return SSHIsTheMachines()
	}
	return among(Launchers())(s)
}

// pluginID is a plugin's id as the runtime's settings name one:
// name@marketplace.
var pluginID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9._-]*$`)

// pluginIDs is why a plugins_enabled list is not ids, "" when it is.
func pluginIDs(ids []string) string {
	for _, id := range ids {
		if !pluginID.MatchString(id) {
			return fmt.Sprintf("%q is not a plugin's id: name@marketplace, as enabledPlugins names it", id)
		}
	}
	return ""
}

// skillNames is why a skills_enabled list is not skill names, "" when it is.
func skillNames(names []string) string {
	for _, n := range names {
		if strings.TrimSpace(n) == "" || strings.ContainsAny(n, "/\\") {
			return fmt.Sprintf("%q is not a skill's name, as its SKILL.md names it", n)
		}
	}
	return ""
}

// envNames holds env to names a shell takes, and leaves out the ones skein
// sets itself: SKEIN_* and the subagent model, which has its own key.
func envNames(m map[string]string) string {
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

func contextRange(n int) string {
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

func warnShare(n int) string {
	if n < MinContextWarn || n > MaxContextWarn {
		return fmt.Sprintf("%d is outside %d to %d, a share of the context limit in percent", n, MinContextWarn, MaxContextWarn)
	}
	return ""
}

func riseWindow(s string) string {
	if d, err := time.ParseDuration(s); err != nil || d < MinContextWindow || d > MaxContextWindow {
		return fmt.Sprintf("%q is not a time from %s to %s, like 30m", s, MinContextWindow, MaxContextWindow)
	}
	return ""
}

func positive(n int) string {
	if n < 1 {
		return fmt.Sprintf("%d is not at least 1", n)
	}
	return ""
}

func account(s string) string {
	if !label.MatchString(s) {
		return fmt.Sprintf("%q is not auto or a home's label (a-z, 0-9, - and _): never a path or an email (R7)", s)
	}
	return ""
}

func duration(s string) string {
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
func window(s string) string {
	if d, err := time.ParseDuration(s); err != nil || d <= 0 {
		return fmt.Sprintf("%q is not a time like 10m or 1h", s)
	}
	return ""
}

func oneLine(s string) string {
	switch {
	case strings.ContainsAny(s, "\n\r"):
		return "is one line, and this one breaks"
	case len([]rune(s)) > MaxLine:
		return fmt.Sprintf("is %d characters, and one line is at most %d", len([]rune(s)), MaxLine)
	}
	return ""
}

// convert is v as k's type, not yet checked, or what it is and what was
// expected.
func (k Key) convert(v any) (any, string) {
	switch k.Type {
	case TypeString:
		if s, ok := v.(string); ok {
			return s, ""
		}
		return nil, wrongKind(kindOf(v), "string", k.oneOf...)
	case TypeInt:
		n, ok := v.(int64)
		switch {
		case !ok:
			return nil, wrongKind(kindOf(v), "integer")
		case n < math.MinInt32 || n > math.MaxInt32:
			return nil, wrongKind(fmt.Sprintf("integer %d", n), fmt.Sprintf("integer from %d to %d", math.MinInt32, math.MaxInt32))
		}
		return int(n), ""
	case TypeBool:
		if b, ok := v.(bool); ok {
			return b, ""
		}
		return nil, wrongKind(kindOf(v), "boolean")
	case TypeTable:
		return stringTable(v)
	case TypeList:
		return stringList(v)
	}
	return nil, "is of a type no key takes"
}

// stringTable is v, a TOML table, as strings by name, or why it is not one.
func stringTable(v any) (any, string) {
	const want = "table of strings, like { NAME = \"value\" },"
	tbl, ok := v.(map[string]any)
	if !ok {
		return nil, wrongKind(kindOf(v), want)
	}
	out := make(map[string]string, len(tbl))
	for _, name := range sortedKeys(tbl) {
		s, ok := tbl[name].(string)
		if !ok {
			return nil, fmt.Sprintf("holds %s at %s, a %s was expected", article(kindOf(tbl[name])), name, want)
		}
		out[name] = s
	}
	return out, ""
}

// stringList is v, a TOML array, as strings, or why it is not one of them.
func stringList(v any) (any, string) {
	arr, ok := v.([]any)
	if !ok {
		return nil, wrongKind(kindOf(v), "list of strings")
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		switch s, ok := e.(string); {
		case !ok:
			return nil, fmt.Sprintf("holds %s, a list of strings was expected", article(kindOf(e)))
		case s == "":
			return nil, "holds an empty string, a list of strings with none empty was expected"
		default:
			out = append(out, s)
		}
	}
	return out, ""
}
