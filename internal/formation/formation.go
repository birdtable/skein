// Package formation is a project's skein.toml: the roster of agents, the
// kinds of throwaway agent, the teams and the phase. It parses and
// checks the file and changes nothing.
package formation

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/layout"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// FileName is the formation file, at the top of the project's fleet repo.
const FileName = "skein.toml"

// Named is how a command names the roster at path in what it prints: the
// file's own name, which --file, SKEIN_FILE or the registry gave, and FileName
// for none. Every word about the roster goes through it, so none says
// skein.toml of another file.
func Named(path string) string {
	if path == "" {
		return FileName
	}
	return filepath.Base(path)
}

// Name is Named of the file f was read from.
func (f *Formation) Name() string { return Named(f.path) }

// Operator is the root of the tree: a person, never an agent. An
// agent with no reports_to reports here.
const Operator = "operator"

// Launchers are the values `launcher` may take. Each has an implementation
// behind launcher.Launcher (R8).
func Launchers() []string { return []string{"tmux", "superset", Claude} }

// SSH is the launcher a roster never names: ssh to a machine of the
// person's own is opt-in by the machine's owner, in machine.toml's
// [launcher], never a default and never a roster someone else wrote (the
// operator, 6 Dec, #188; #4422).
const SSH = "ssh"

// SSHIsTheMachines is why a roster's launcher "ssh", or its host, is
// refused: the words after the key.
func SSHIsTheMachines() string {
	return `"ssh" is the machine's to choose, never a roster's: its owner sets [launcher] kind = "ssh" and host in machine.toml (skein's config folder, ~/.config/skein/machine.toml)`
}

// Claude is Claude Code: a runtime, and a launcher too (claude --bg).
const Claude = "claude"

// Runtimes are the values `runtime` may take: the agent CLI behind a session.
// Claude Code is the only one today; Codex is designed.
var Runtimes = []string{Claude}

// The context a Claude session may compact at: the range Claude Code accepts
// for its auto-compact window. Out of it, Claude ignores the
// value, so check refuses it.
const (
	MinContext = 100_000
	MaxContext = 1_000_000
)

// Starts are the values an agent's `start` may take: auto is started by
// apply, on-demand only by spawn.
var Starts = []string{"auto", "on-demand"}

// Never is the idle_timeout that never fires.
const Never = "never"

// A Formation is one parsed skein.toml.
type Formation struct {
	// Clones is machine.toml's [clones], filled by Load and config.Load:
	// the machine's, never the roster's, so a roster moves unchanged.
	Clones map[string]string `toml:"-"`

	Project  string `toml:"project"`
	Skein    string `toml:"skein"`
	Launcher string `toml:"launcher"`
	// Runtime is the project's default runtime, "" for claude. An agent or
	// a kind may name another.
	Runtime string `toml:"-"`
	// RuntimeTable is the file's runtime as written: the old plain
	// runtime = "<name>", or the [runtime] table, whose use names the runtime
	// and whose [runtime.<name>] blocks config reads.
	RuntimeTable any `toml:"runtime"`
	Cap          int `toml:"cap"`
	// Home is where the project's clones and worktrees live, "" for
	// ${XDG_DATA_HOME:-~/.local/share}/skein/<project>.
	Home string `toml:"home"`
	// HeldNoteTTL is how long a note waits in an agent's inbox before it is
	// dropped, unread, with its sender told: "" for DefaultHeldNoteTTL, or
	// "never".
	HeldNoteTTL string `toml:"held_note_ttl"`
	// StandDownUnreadAfter is how long a stand-down an idle agent's hook has
	// not read blocks a park: "" for DefaultStandDownUnread, "never" for
	// no limit.
	StandDownUnreadAfter string `toml:"standdown_unread_after"`
	// RunsWarnPerHour is how many lines the ledger may gain in an hour before
	// doctor says so: 0 for DefaultRunsWarnPerHour (#417).
	RunsWarnPerHour int `toml:"runs_warn_per_hour"`
	// Budgets is [budgets], read and checked through facts/roster/read by
	// app/usage: per_run, per_item, warn_at and the windows.
	Budgets map[string]any `toml:"budgets"`
	// TrustFolders is whether a start marks the folders skein hands the
	// runtime trusted in the start's config home first, so no trust dialog
	// waits on a person: nil for DefaultTrustFolders, false for none.
	TrustFolders *bool  `toml:"trust_folders"`
	Phase        *Phase `toml:"phase"`
	// Talk is how skein treats an agent the operator has focused on.
	Talk *Talk `toml:"talk"`
	// Send is how send and release meet the fleet's turn.
	Send *Send `toml:"send"`
	// RunLog is how a run-log line is written through the forge.
	RunLog *RunLogTable `toml:"runlog"`
	// Sweep is [sweep]: the worker's round when nothing changes, and the
	// restart of an on-demand agent that went down with live work.
	Sweep *Sweep `toml:"sweep"`
	// Report is [report]: how the morning report reads its window, and the
	// counts that flag an agent in its night in numbers.
	Report *Report `toml:"report"`
	// Notify is [notify]: who is told what, by which channel and when.
	Notify *Notify `toml:"notify"`
	// Brief is [brief]: how a start's context is estimated (brief.go).
	Brief *Brief `toml:"brief"`
	// Lanes are [lanes]: the groups of agents that may message each other
	// across teams (G-522). facts/roster/read checks each lane against the
	// roster; send reads them there.
	Lanes map[string][]string `toml:"lanes"`
	// Phases are what each phase allows, by the phase file's name for it:
	// [states.<name>] folded in as the file is read, with the rollout a
	// [phases.<name>] keeps. A phase the file names and this map lacks is
	// unread, never "allow everything".
	Phases map[string]PhaseRules `toml:"phases"`
	// States are [states.<name>]: what each state allows. The four keys
	// moved here from [phases.<name>], which is refused where it still sets
	// one, so every reader of a phase's rules reads them from one place.
	States map[string]StateRules `toml:"states"`
	// Gate is [gate]; Rules holds [rules.irreversible], what the gate holds.
	Gate  *Gate  `toml:"gate"`
	Rules *Rules `toml:"rules"`
	// Runs is where the run logs are: the brief's log and NOW line, and the
	// morning report's E2E verdicts.
	Runs *Runs `toml:"runs"`
	// Superset is where the Superset launcher makes the workspaces, and how
	// it lays them out.
	Superset *Superset       `toml:"superset"`
	Teams    map[string]Team `toml:"teams"`
	// Repos are [repos."owner/name"]: a repository's own settings, by the
	// repo as the agents name it (#3482).
	Repos map[string]RepoSettings `toml:"repos"`

	// Record is [record], nil when the file has none (record.go).
	Record *Record `toml:"record"`

	Agents []Agent `toml:"agent"`
	Kinds  []Kind  `toml:"kind"`
	// Entries are [agents], the roster one line per agent:
	// name, kind, team, reports_to and where it works. Parse appends
	// each to Agents, in the file's order, so every reader sees one list.
	Entries map[string]Entry `toml:"agents"`
	// Defaults is [defaults], every agent's settings in this project.
	// internal/config reads and checks it, with each key's line.
	Defaults map[string]any `toml:"defaults"`

	// path and source are kept so an error can name the file and the line,
	// and lines is where each key is, read by go-toml's parser.
	path   string
	source []byte
	lines  fileLines
	// unknown are the keys the file holds that skein does not know and
	// warns of, each outside the security class (#1780).
	unknown []keyclass.Unknown
	// filed are the kinds kinds/ beside the file declares, which the
	// checks read before Parse adds them to Kinds.
	filed []Kind
}

// Unknown are the keys the file holds that skein does not know, outside
// the security class: read past, and told as warnings by check (#1780).
func (f *Formation) Unknown() []keyclass.Unknown { return f.unknown }

// Superset is [superset]: Project, the launcher's project the workspaces
// go in, by its id or its name (without it, the one named as skein's
// project is), and Workspaces, every agent's workspace layout unless its
// own says another (internal/kernel/layout).
type Superset struct {
	Project    string `toml:"project"`
	Workspaces string `toml:"workspaces"`
}

// SupersetProject is [superset] project, "" when unset.
func (f *Formation) SupersetProject() string { return f.launcherTable().Project }

// launcherTable is the launcher's table, the zero one when the file has none.
func (f *Formation) launcherTable() (t Superset) {
	if f.Superset != nil {
		t = *f.Superset
	}
	return t
}

// WorkspaceLayout is the layout of agent's workspace: its own
// superset_workspaces, else the project's, else clone. An agent the
// roster does not name, such as a kind's instance, has the project's.
func (f *Formation) WorkspaceLayout(agent string) string {
	own := ""
	for _, a := range f.Agents {
		if a.Name == agent {
			own = a.Workspaces
		}
	}
	return layout.Of(own, f.launcherTable().Workspaces)
}

// Phase names the file the live phase is read from, on the default branch of
// repo. With no [phase] the project is always building.
type Phase struct {
	Repo string `toml:"repo"`
	File string `toml:"file"`
	// MaxAge is how old a cached read may be before it is unread, "" for
	// DefaultMaxAge.
	MaxAge string `toml:"max_age"`
}

// DefaultMaxAge is the phase cache's limit: a cached phase older than this is unread.
const DefaultMaxAge = 10 * time.Minute

// Age is MaxAge as a duration.
func (p Phase) Age() time.Duration {
	if d, ok := ParseDuration(p.MaxAge); ok {
		return d
	}
	return DefaultMaxAge
}

// PhaseRules is what one phase allows: who may start, where a push may go,
// and whether the phase runs with nobody at the keyboard, from its
// [states.<name>], and its rollout, from [phases.<name>].
type PhaseRules struct {
	Roles []string `toml:"roles"` // a role or kind name, or "*"
	Repos []string `toml:"repos"` // owner/name, or "*": where the gate lets a push reach
	// Unattended is a phase nobody watches: AskUserQuestion is denied to
	// every agent but those Ask names.
	Unattended bool `toml:"unattended"`
	// Ask are the agents, by name or kind, that may still ask a person.
	Ask []string `toml:"ask"`
	// Tell is the notice kinds a person is still sent while unattended:
	// [states.<name>] tell, which only [states] sets.
	Tell []string `toml:"-"`
	// AskMode is [states.<name>] ask_mode, which only [states] sets.
	AskMode string `toml:"-"`
}

// Allows is whether list, a roles or repos list, holds v or "*".
func Allows(list []string, v string) bool {
	return slices.Contains(list, "*") || (v != "" && slices.Contains(list, v))
}

// Gate is [gate]: what a landing needs. Commands and AllowPaths are read
// only to refuse them: [rules.irreversible] holds what they did.
type Gate struct {
	Commands   []string `toml:"commands"`
	AllowPaths []string `toml:"allow_paths"`
	// LandRequires is what a push to the repo's default branch must have
	// before the gate lets it through: "verdict", a tree the run logs show
	// E2E proved. Empty records a landing with none and holds nothing.
	// A push carrying only allow_paths skips the rule, strict or not.
	LandRequires string `toml:"land_requires"`
}

// Rules is [rules]: only irreversible is a key of the roster's.
type Rules struct {
	Irreversible *Irreversible `toml:"irreversible"`
}

// Irreversible is [rules.irreversible] as the roster's check reads it: the
// tags a phase holds and the paths a held push may still carry. The gate
// reads the table through facts/roster/read.Irreversible.
type Irreversible struct {
	Tags       []string `toml:"tags"`
	AllowPaths []string `toml:"allow_paths"`
}

// Source is the roster as it was read.
func (f *Formation) Source() []byte { return f.source }

// LandVerdict is [gate] land_requires for a landing that needs a verdict.
const LandVerdict = "verdict"

// Runs is [runs]: the run logs are the Markdown files under Dir on the
// default branch of Repo. A team's log is under Dir/<team>/ when that
// folder is there.
type Runs struct {
	Repo string `toml:"repo"`
	Dir  string `toml:"dir"`
}

// RunsFor is where team's run logs are: the team's own runs, else the
// project's [runs], and false when neither is set. at names the table it
// came from, as check and config show print it.
func (f *Formation) RunsFor(team string) (r Runs, at string, ok bool) {
	if t, ok := f.Teams[team]; ok && t.Runs != nil {
		return *t.Runs, "[teams." + team + "] runs", true
	}
	if f.Runs != nil {
		return *f.Runs, "[runs]", true
	}
	return Runs{}, "", false
}

// A RunLog is one place run logs are read from, and who reads them there.
type RunLog struct {
	Runs
	// At is the table it is set in; Teams are the teams that read it, none
	// for the project's [runs] alone.
	At      string
	Teams   []string
	Project bool
}

// RunLogs are every place the project's run logs are read from, the
// project's [runs] first, then each team's by name, one entry a repo and
// folder.
func (f *Formation) RunLogs() []RunLog {
	var out []RunLog
	same := func(a, b Runs) bool { return a.Repo == b.Repo && a.Folder() == b.Folder() }
	if f.Runs != nil {
		out = append(out, RunLog{Runs: *f.Runs, At: "[runs]", Project: true})
	}
	for _, name := range sortedKeys(f.Teams) {
		r := f.Teams[name].Runs
		if r == nil {
			continue
		}
		i := slices.IndexFunc(out, func(l RunLog) bool { return same(l.Runs, *r) })
		if i < 0 {
			out = append(out, RunLog{Runs: *r, At: "[teams." + name + "] runs"})
			i = len(out) - 1
		}
		out[i].Teams = append(out[i].Teams, name)
	}
	return out
}

// DefaultRunsDir is where init writes the first run log.
const DefaultRunsDir = "docs/runs"

// Folder is Dir, or DefaultRunsDir.
func (r Runs) Folder() string {
	if r.Dir == "" {
		return DefaultRunsDir
	}
	return strings.Trim(filepath.ToSlash(r.Dir), "/")
}

// IsRepo is whether repo is owner/name, a repo CloneDir can place.
func IsRepo(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && owner != "" && name != "" && !strings.Contains(name, "/") && !strings.Contains(repo, "..")
}

// CloneDir is the main clone of repo, owner/name: the person's own where
// machine.toml's [clones] names one (#143), else
// <home>/repos/<owner>/<name>. A repo that is not owner/name is an error.
func (f *Formation) CloneDir(d paths.Dirs, repo string) (string, error) {
	if !IsRepo(repo) {
		return "", fmt.Errorf("%q is not a repo as owner/name", repo)
	}
	if p, ok := f.Clones[repo]; ok {
		return d.Expand(p)
	}
	owner, name, _ := strings.Cut(repo, "/")
	home, err := f.HomeDir(d)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "repos", owner, name), nil
}

// A Team is a share of the cap and, from two agents up, a lead.
type Team struct {
	// Share is a fraction of the cap, above 0 and at most 1.
	Share float64 `toml:"share"`
	Lead  string  `toml:"lead"`
	// Runs is where the team's run logs are, nil for the project's [runs]:
	// an inline table in [teams.<team>], so the team's table holds it whole.
	Runs *Runs `toml:"runs"`
}

// An Agent is one [[agent]] block. Empty strings and zero numbers are unset,
// left to the role's defaults.
type Agent struct {
	Name      string `toml:"name"`
	Role      string `toml:"role"`
	Team      string `toml:"team"`
	ReportsTo string `toml:"reports_to"`
	Start     string `toml:"start"`
	Repo      string `toml:"repo"`
	Worktree  string `toml:"worktree"`
	// Dir adopts a folder that already exists, instead of <home>/agents/<name>.
	Dir  string `toml:"dir"`
	Card string `toml:"card"`
	// Summary is what the agent is responsible for, one line, for the agent
	// and for a person to read: the brief tells it at every start and
	// compaction, and the view shows it. Optional.
	Summary string `toml:"summary"`
	Model   string `toml:"model"`
	Effort  string `toml:"effort"`
	Runtime string `toml:"runtime"`
	// Account is the Claude account the agent runs on: a config home's
	// label or a cswap account (a pin), or "auto", cswap's choice, which is
	// also what unset means.
	Account string `toml:"account"`
	// Context is the token count the session compacts at:
	// one key on agents and kinds, which the runtime translates.
	Context     int      `toml:"context"`
	Tools       []string `toml:"tools"`
	MCP         []string `toml:"mcp"`
	IdleTimeout string   `toml:"idle_timeout"`
	StartPrompt string   `toml:"start_prompt"`
	// RemoteControl is read only so that config can refuse it with the place
	// it moved to.
	RemoteControl *bool `toml:"remote_control"`
	// Workspaces is superset_workspaces: the agent's own workspace layout,
	// "" for the project's.
	Workspaces string `toml:"superset_workspaces"`

	// entry is an agent read from [agents], and line where it is.
	entry bool
	line  int
}

// An Entry is one agent in [agents]. Its settings live in kinds/<kind>.toml
// and agents/<name>.toml, never here.
type Entry struct {
	Kind      string `toml:"kind"`
	Team      string `toml:"team"`
	ReportsTo string `toml:"reports_to"`
	Summary   string `toml:"summary"`
	Start     string `toml:"start"`
	Repo      string `toml:"repo"`
	// Worktree is the agent's own folder and branch, its name when unset.
	Worktree string `toml:"worktree"`
	Dir      string `toml:"dir"`
	// Workspaces is the agent's own workspace layout, as an [[agent]]'s.
	Workspaces string `toml:"superset_workspaces"`
}

// Entry is whether the agent is one line of [agents] rather than an
// [[agent]] block, the single-file form that keeps working.
func (a Agent) Entry() bool { return a.entry }

// Branch is the branch the agent's folder is made on and its pull requests
// are pushed from: skein/<name>, or its worktree's name where the roster
// gives another.
func (a Agent) Branch() string {
	return workspace.BranchOf(a.Name, a.Worktree)
}

// Parent is who the agent reports to: reports_to, or the operator.
func (a Agent) Parent() string {
	if a.ReportsTo == "" {
		return Operator
	}
	return a.ReportsTo
}

// OnDemand is an agent only skein start starts, or a note sent to it wakes.
func (a Agent) OnDemand() bool { return a.Start == "on-demand" }

// A Kind is one [[kind]] block: a throwaway agent declared once.
type Kind struct {
	Name string `toml:"name"`
	Card string `toml:"card"`
	// Summary is each instance's one line of what it is responsible for,
	// as an agent's is.
	Summary  string `toml:"summary"`
	Model    string `toml:"model"`
	Runtime  string `toml:"runtime"`
	Account  string `toml:"account"` // as an agent's
	Context  int    `toml:"context"`
	Max      int    `toml:"max"`
	Worktree bool   `toml:"worktree"`
	// filed is a kind kinds/ declares: its file's keys are config's to
	// check, where an unset max or ttl is no limit, not a fault.
	filed bool
}

// Load reads and checks the formation file at path, with machine.toml's
// [clones] from d's config folder. A file it cannot read is an error naming
// the file and the line, never the defaults.
func Load(d paths.Dirs, path string) (*Formation, error) {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil, err
	}
	b, err := files.Read(path, maxFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &NoRosterError{Path: path}
	}
	if big := (*spec.TooBig)(nil); errors.As(err, &big) {
		big.Path = filepath.Base(path) // named as the config tree names it
	}
	if err != nil {
		return nil, err
	}
	f, err := Parse(path, b)
	if err == nil {
		f.Clones = machineClones(files, d)
	}
	return f, err
}

// maxFile is the most of a roster file read, as machine.toml's reader holds
// its own.
const maxFile = 1 << 20

// machineClones is machine.toml's [clones] in d's config folder, nil where
// it can't be read: config.Load is what says a machine.toml does not read.
func machineClones(files spec.ConfigFiles, d paths.Dirs) map[string]string {
	if d.Config == "" {
		return nil
	}
	c, err := files.Machine(filepath.Join(d.Config, "machine.toml"))
	if err != nil {
		return nil
	}
	return c.MachineClones()
}

// A NoRosterError is a roster file that is not there.
type NoRosterError struct{ Path string }

func (e *NoRosterError) Error() string {
	abs, err := filepath.Abs(e.Path)
	if err != nil {
		abs = e.Path
	}
	if filepath.Base(e.Path) == FileName && !strings.ContainsRune(e.Path, filepath.Separator) {
		return fmt.Sprintf("no %s in %s: run skein from a fleet folder, one that holds a %s, or name one with --file", FileName, filepath.Dir(abs), FileName)
	}
	return fmt.Sprintf("%s does not exist: name a roster that does with --file, or run skein from a fleet folder", abs)
}

func (e *NoRosterError) Unwrap() error { return fs.ErrNotExist }

// Parse reads and checks a formation held in memory. path is only for the
// errors.
func Parse(path string, b []byte) (*Formation, error) {
	f := &Formation{path: path, source: b, lines: readLines(b)}
	if err := f.strayInAgents(); err != nil {
		return nil, err
	}
	// A key skein does not know is a typo until proven otherwise. In the
	// security class it is refused, since a typo read as the default leaves
	// a guard off; any other is a warning, read past, so a roster written
	// for a newer skein still reads here (#1780). [defaults] is a map:
	// config checks its keys, with the nearest name.
	err := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(f)
	var de *toml.DecodeError
	if missing, ok := errors.AsType[*toml.StrictMissingError](err); ok {
		var errs []error
		gone := map[string]bool{}
		for _, e := range missing.Errors {
			k := f.lines.keyAt(&e)
			row, _ := e.Position()
			if path, msg, ok := removedKey(k); ok {
				if !gone[path] {
					gone[path] = true
					errs = append(errs, f.errAt(row, "%s", msg))
				}
				continue
			}
			msg := strings.Join(k, ".") + " is not a key skein knows"
			near := nearest.Key(Formation{}, k)
			if near != "" {
				msg += ". Did you mean " + near + "?"
			}
			if keyclass.Refused(k, near) {
				errs = append(errs, f.errAt(row, "%s", msg))
				continue
			}
			f.unknown = append(f.unknown, keyclass.Unknown{Line: row, Msg: msg})
		}
		if len(errs) > 0 {
			return nil, errors.Join(errs...)
		}
		*f = Formation{path: f.path, source: f.source, lines: f.lines, unknown: f.unknown} // nothing of the strict read kept
		err = toml.NewDecoder(bytes.NewReader(b)).Decode(f)                                // the same file, its unknown keys read past
	}
	switch {
	case errors.As(err, &de):
		row, _ := de.Position()
		msg := strings.TrimPrefix(de.Error(), "toml: ")
		if k := de.Key(); len(k) > 0 && k[0] == "launcher" && strings.Contains(msg, "table") {
			msg = "[launcher] is a table of machine.toml's: " + SSHIsTheMachines() // the machine's shape, written in a roster
		} else if len(k) > 0 && strings.HasPrefix(msg, "cannot decode") {
			msg = strings.Join(k, ".") + ": " + msg // go-toml's own names the Go field, not the key
		}
		return nil, f.errAt(row, "%s", msg)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := f.readRuntime(); err != nil {
		return nil, err
	}
	f.addEntries()
	f.foldStates()
	f.filed = f.fileKinds()
	if row, ok := f.removed("verdicts"); ok {
		return nil, f.errAt(row, "verdicts is no longer a key: nothing reads it, so delete it")
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	// A kind's file and an agent's own are where their settings live
	// (v0.4.0): every reader of the roster sees them as it saw the blocks.
	f.Kinds = append(f.Kinds, f.filed...)
	f.agentFiles()
	return f, nil
}

// removedKey is the refusal for k, or for the key k is part of, when a
// version took that key away: the key's path as keyclass names it, and
// keyclass's words. A phase's key is named under phases.<name>, and a
// [[kind]] block's by its own name, as a kind's file sets it.
func removedKey(k []string) (string, string, bool) {
	var paths []string
	for i := 1; i <= len(k); i++ {
		paths = append(paths, strings.Join(k[:i], "."))
	}
	switch {
	case len(k) >= 3 && k[0] == "phases":
		paths = append(paths, "phases.<name>."+strings.Join(k[2:], "."))
	case len(k) == 2 && k[0] == "kind":
		paths = append(paths, k[1])
	}
	for _, path := range paths {
		if msg, ok := keyclass.Removed(path); ok {
			return path, msg, true
		}
	}
	return "", "", false
}

// removed is the line of key where the file still sets it, in any form:
// a key, a table or an array of tables.
func (f *Formation) removed(key string) (int, bool) {
	for _, m := range []map[string]int{f.lines.keys, f.lines.headers, f.lines.tables} {
		if row, ok := m[key]; ok {
			return row, true
		}
	}
	return 0, false
}

// readRuntime sets Runtime from the file's runtime: a name, or the [runtime]
// table, which holds use and one table for each runtime skein knows.
func (f *Formation) readRuntime() error {
	switch v := f.RuntimeTable.(type) {
	case nil:
	case string:
		f.Runtime = v
	case map[string]any:
		var errs []error
		for _, name := range sortedByLine(f.lines, "runtime", v) {
			_, block := v[name].(map[string]any)
			use, isUse := v[name].(string)
			switch {
			case name == "use" && isUse:
				f.Runtime = use
			case !block:
				errs = append(errs, f.errAt(f.line("runtime."+name), `[runtime] holds use = "<name>" and the [runtime.<name>] tables, not %s`, name))
			case !slices.Contains(Runtimes, name):
				errs = append(errs, f.errAt(f.line("runtime."+name), "runtime %q is not one of %s", name, strings.Join(Runtimes, ", ")))
			}
		}
		return errors.Join(errs...)
	default:
		return f.errAt(f.line("runtime"), `runtime is a table: [runtime] use = "<name>", and the runtime's keys in [runtime.<name>]`)
	}
	return nil
}

// phasesAsWritten is each [phases.<name>]'s keys as the file writes them,
// whether as a table or inline; nil when the file does not decode so, which
// the decoder has already said.
func (f *Formation) phasesAsWritten() map[string]map[string]any {
	var raw struct {
		Phases map[string]map[string]any `toml:"phases"`
	}
	if toml.Unmarshal(f.source, &raw) != nil {
		return nil
	}
	return raw.Phases
}

// strayInAgents refuses a value under [agents] that is not an agent's line.
// TOML puts every key below a header in that table, so a project-level key
// written after [agents] lands there, and the decoder's own answer is a type
// mismatch for formation.Entry, which names nothing a person wrote (L-03). A
// file that does not parse is left to the decoder, which says where.
func (f *Formation) strayInAgents() error {
	var raw struct {
		Agents map[string]any `toml:"agents"`
	}
	if err := toml.Unmarshal(f.source, &raw); err != nil {
		return nil //nolint:nilerr // the decoder below reports it, with its line
	}
	var errs []error
	for _, name := range sortedByLine(f.lines, "agents", raw.Agents) {
		if _, ok := raw.Agents[name].(map[string]any); ok {
			continue
		}
		msg := fmt.Sprintf("agents.%s is not an agent's line: [agents] holds one per agent, such as builder = { kind = \"builder\", repo = \"owner/name\" }, and a key written below [agents] lands in it. Move %s above [agents]", name, name)
		if s := nearest.Name(name, nearest.Keys(Formation{}, nil)); s != "" {
			msg += ". Did you mean " + s + "?"
		}
		errs = append(errs, f.errAt(f.line("agents."+name), "%s", msg))
	}
	return errors.Join(errs...)
}

// addEntries appends [agents] to Agents in the order the file has them,
// which is the roster's order everywhere else.
func (f *Formation) addEntries() {
	for _, name := range sortedByLine(f.lines, "agents", f.Entries) {
		e := f.Entries[name]
		wt := e.Worktree
		if wt == "" {
			wt = name
		}
		f.Agents = append(f.Agents, Agent{
			Name: name, Role: e.Kind, Team: e.Team, ReportsTo: e.ReportsTo, Summary: e.Summary,
			Start: e.Start, Repo: e.Repo, Worktree: wt, Dir: e.Dir, Workspaces: e.Workspaces,
			entry: true, line: f.lines.keys["agents."+name],
		})
	}
}

// Path is the file the formation was read from.
func (f *Formation) Path() string { return f.path }

// names are what an agent or kind may be called: the session is given it, and
// tmux names a session after it, so nothing a shell or tmux reads specially.
var names = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// IsName is whether s is a name a project, an agent or a kind may take.
func IsName(s string) bool { return names.MatchString(s) }

// Validate checks the formation: the fields, then the
// tree. Every problem is returned, not only the first.
func (f *Formation) Validate() error {
	var errs []error
	errs = append(errs, f.checkTop()...)
	byName, more := f.checkAgents()
	errs = append(errs, more...)
	errs = append(errs, f.checkKinds(byName)...)
	errs = append(errs, f.checkTeams(byName)...)
	errs = append(errs, f.checkNotify(byName)...)
	errs = append(errs, f.checkTree(byName)...)
	return errors.Join(errs...)
}

func (f *Formation) checkTop() []error {
	var errs []error
	bad := func(line int, format string, a ...any) { errs = append(errs, f.errAt(line, format, a...)) }
	if f.Project == "" {
		bad(f.line("project"), "project is not set")
	} else if !names.MatchString(f.Project) {
		bad(f.line("project"), "project %q is not a name: lower case letters, digits and -", f.Project)
	}
	if f.Skein == "" {
		bad(f.line("skein"), "skein, the version this project pins, is not set")
	}
	switch {
	case f.Launcher == SSH:
		bad(f.line("launcher"), "launcher %s", SSHIsTheMachines())
	case !slices.Contains(Launchers(), f.Launcher):
		bad(f.line("launcher"), "launcher %q is not one of %s", f.Launcher, strings.Join(Launchers(), ", "))
	}
	if err := checkDuration(f.StandDownUnreadAfter); err != nil {
		bad(f.line("standdown_unread_after"), "standdown_unread_after %v", err)
	}
	if f.RunsWarnPerHour < 0 {
		bad(f.line("runs_warn_per_hour"), "runs_warn_per_hour %d is below 0: leave it out for the default, %d lines an hour", f.RunsWarnPerHour, DefaultRunsWarnPerHour)
	}
	if err := checkDuration(f.HeldNoteTTL); err != nil {
		bad(f.line("held_note_ttl"), "held_note_ttl %v", err)
	}
	if f.Talk != nil {
		if err := checkDuration(f.Talk.Window); err != nil {
			bad(f.line("talk.window"), "[talk] window %v", err)
		} else if d, ok := ParseDuration(f.Talk.Window); ok && d > MaxTalkWindow {
			bad(f.line("talk.window"), "[talk] window %q is over the longest focus, %s", f.Talk.Window, strings.TrimSuffix(MaxTalkWindow.String(), "0m0s"))
		}
	}
	if f.Brief != nil && (f.Brief.CharsPerToken < 0 || f.Brief.CharsPerToken > MaxCharsPerToken) {
		bad(f.line("brief.chars_per_token"), "[brief] chars_per_token %d is not between 1 and %d: leave it out for the default, %d", f.Brief.CharsPerToken, MaxCharsPerToken, DefaultCharsPerToken)
	}
	if f.Brief != nil && f.Brief.MaxChars != 0 && (f.Brief.MaxChars < MinBriefChars || f.Brief.MaxChars > spec.BriefMax) {
		bad(f.line("brief.max_chars"), "[brief] max_chars %d is not between %d and %d: leave it out for the default, %d", f.Brief.MaxChars, MinBriefChars, spec.BriefMax, spec.BriefMax)
	}
	f.checkSend(bad)
	f.checkRunLog(bad)
	f.checkSweep(bad)
	f.checkReport(bad)
	if f.Cap < 1 {
		bad(f.line("cap"), "cap is %d, and at least 1 agent has to fit", f.Cap)
	}
	if f.Phase != nil && (f.Phase.Repo == "" || f.Phase.File == "") {
		bad(f.line("phase"), "[phase] needs both repo and file")
	}
	if f.Phase != nil {
		if err := checkDuration(f.Phase.MaxAge); err != nil || f.Phase.MaxAge == Never {
			bad(f.line("phase.max_age"), "[phase] max_age %q is not a time like 10m", f.Phase.MaxAge)
		}
	}
	if why := layout.Check(layout.ProjectKey, f.launcherTable().Workspaces); why != "" {
		// The launcher table's workspaces key: the agent's own key, dotted.
		bad(f.line(strings.Replace(layout.AgentKey, "_", ".", 1)), "%s", why)
	}
	errs = append(errs, f.checkPhases()...)
	errs = append(errs, f.checkRepos()...)
	errs = append(errs, f.checkRecord()...)
	return errs
}

// checkAgents checks each [[agent]] on its own, and returns them by name.
func (f *Formation) checkAgents() (map[string]*Agent, []error) {
	var errs []error
	bad := func(line int, format string, a ...any) { errs = append(errs, f.errAt(line, format, a...)) }
	byName := map[string]*Agent{}
	folders := map[string]string{}
	for i := range f.Agents {
		a := &f.Agents[i]
		at := a.line
		if !a.entry {
			at = f.line("agent[" + strconv.Itoa(i) + "]")
		}
		switch {
		case a.Name == "":
			bad(at, "agent %d has no name", i+1)
			continue
		case !names.MatchString(a.Name) || a.Name == Operator:
			bad(at, "agent name %q is not a name skein can give a session", a.Name)
		case byName[a.Name] != nil:
			bad(at, "agent %s is declared twice", a.Name)
		}
		byName[a.Name] = a
		if a.Role == "" && a.entry {
			bad(at, "agent %s has no kind", a.Name)
		} else if a.Role == "" {
			bad(at, "agent %s has no role", a.Name)
		}
		if a.Repo == "" || a.Worktree == "" {
			// Status matches a session to its agent by folder (R5), so the
			// folder has to be the agent's own.
			bad(at, "agent %s needs a repo and a worktree of its own", a.Name)
		} else if !IsRepo(a.Repo) {
			// beside the name's check: a repo skein cannot clone or reach is
			// refused as a name it cannot give a session is
			bad(at, "agent %s repo %q is not owner/name", a.Name, a.Repo)
		} else if other, ok := folders[a.Repo+"\x00"+a.Worktree]; ok {
			bad(at, "agents %s and %s share the worktree %s, and each needs its own", other, a.Name, a.Worktree)
		} else {
			folders[a.Repo+"\x00"+a.Worktree] = a.Name
		}
		for _, why := range f.checkSettings(a) {
			bad(at, "agent %s: %s", a.Name, why)
		}
		if _, ok := f.Teams[a.Team]; a.Team != "" && !ok {
			bad(at, "agent %s is on team %s, which has no [teams.%s]", a.Name, a.Team, a.Team)
		}
	}
	return byName, errs
}

// checkSettings is what is wrong with an agent's own values, each as the
// words after "agent <name>: ".
func (f *Formation) checkSettings(a *Agent) []string {
	var out []string
	if a.Start != "" && !slices.Contains(Starts, a.Start) {
		out = append(out, fmt.Sprintf("start %q is not one of %s", a.Start, strings.Join(Starts, ", ")))
	}
	if err := checkSummary(a.Summary); err != "" {
		out = append(out, "summary "+err)
	}
	if a.Account != "" && !accountOK.MatchString(a.Account) {
		out = append(out, fmt.Sprintf("account %q is not auto or a home's label (a-z, 0-9, - and _)", a.Account))
	}
	if err := checkDuration(a.IdleTimeout); err != nil {
		out = append(out, fmt.Sprintf("idle_timeout %v", err))
	}
	if err := f.checkRuntime(a.Runtime, a.Context); err != "" {
		out = append(out, err)
	}
	if why := layout.Check(layout.AgentKey, a.Workspaces); why != "" {
		out = append(out, why)
	}
	return out
}

func (f *Formation) checkKinds(byName map[string]*Agent) []error {
	var errs []error
	bad := func(line int, format string, a ...any) { errs = append(errs, f.errAt(line, format, a...)) }
	kinds := map[string]bool{}
	for i, k := range f.Kinds {
		at := f.line("kind[" + strconv.Itoa(i) + "]")
		switch {
		case k.Name == "":
			bad(at, "kind %d has no name", i+1)
			continue
		case !names.MatchString(k.Name):
			bad(at, "kind name %q is not a name", k.Name)
		case kinds[k.Name] || byName[k.Name] != nil:
			bad(at, "kind %s has the name of another kind or agent", k.Name)
		}
		kinds[k.Name] = true
		if k.filed {
			continue
		}
		if err := f.checkRuntime(k.Runtime, k.Context); err != "" {
			bad(at, "kind %s: %s", k.Name, err)
		}
		if err := checkSummary(k.Summary); err != "" {
			bad(at, "kind %s: summary %s", k.Name, err)
		}
		if k.Account != "" && !accountOK.MatchString(k.Account) {
			bad(at, "kind %s: account %q is not auto or a home's label (a-z, 0-9, - and _)", k.Name, k.Account)
		}
		if k.Max < 1 {
			bad(at, "kind %s: max is %d, and at least 1 has to run", k.Name, k.Max)
		}
	}
	return errs
}

// checkTeams holds the rule for leads: a team has a lead only if it
// runs two or more agents, and the lead is one of them.
func (f *Formation) checkTeams(byName map[string]*Agent) []error {
	var errs []error
	members := map[string]int{}
	for _, a := range f.Agents {
		members[a.Team]++
	}
	for _, name := range sortedKeys(f.Teams) {
		t := f.Teams[name]
		at := f.line("teams." + name)
		if t.Share <= 0 || t.Share > 1 {
			errs = append(errs, f.errAt(at, "team %s: share %v is not above 0 and at most 1", name, t.Share))
		}
		switch {
		case t.Lead == "" && members[name] >= 2:
			errs = append(errs, f.errAt(at, "team %s runs %d agents and has no lead", name, members[name]))
		case t.Lead != "" && members[name] < 2:
			errs = append(errs, f.errAt(at, "team %s has a lead and %d agent, and a team of one has no lead", name, members[name]))
		case t.Lead != "" && (byName[t.Lead] == nil || byName[t.Lead].Team != name):
			errs = append(errs, f.errAt(at, "team %s: lead %s is not one of its agents", name, t.Lead))
		}
	}
	return errs
}

// checkTree holds the tree rules: every reports_to resolves, there are no
// cycles, and so every chain ends at the operator.
func (f *Formation) checkTree(byName map[string]*Agent) []error {
	var errs []error
	for i, a := range f.Agents {
		if a.Name == "" {
			continue
		}
		p := a.Parent()
		if p != Operator && byName[p] == nil {
			errs = append(errs, f.errAt(f.agentLine(i, "reports_to"), "agent %s reports to %s, which is neither an agent nor the operator", a.Name, p))
			continue
		}
		seen := map[string]bool{a.Name: true}
		for p != Operator {
			next := byName[p]
			if next == nil {
				break // reported on its own agent
			}
			if seen[p] {
				errs = append(errs, f.errAt(f.agentLine(i, ""), "agent %s is in a reporting loop through %s", a.Name, p))
				break
			}
			seen[p] = true
			p = next.Parent()
		}
	}
	return errs
}

// HomeDir is the project's home, with ~ expanded: home, or
// ${XDG_DATA_HOME:-~/.local/share}/skein/<project>, as d has them.
func (f *Formation) HomeDir(d paths.Dirs) (string, error) {
	return d.ProjectHome(f.Project, f.Home)
}

// AgentDir is where agent a works: its dir, or <home>/agents/<name>.
func (f *Formation) AgentDir(d paths.Dirs, a Agent) (string, error) {
	return d.AgentDir(f.Project, f.Home, a.Name, a.Dir)
}

// AddDir is where an add_dirs entry p points: ~/ is the person's home, a
// relative path is under home (as the state folder's paths are).
func (f *Formation) AddDir(d paths.Dirs, p string) (string, error) {
	return d.AddDir(f.Project, f.Home, p)
}

// AddDirs are the folders entries point to, each as AddDir has it: the one
// place an add_dirs list is resolved, for the launch's --add-dir, the brief,
// setup and check alike.
func (f *Formation) AddDirs(d paths.Dirs, entries []string) ([]string, error) {
	out := make([]string, 0, len(entries))
	for _, p := range entries {
		dir, err := f.AddDir(d, p)
		if err != nil {
			return nil, fmt.Errorf("add_dirs %s: %w", p, err)
		}
		out = append(out, dir)
	}
	return out, nil
}

// RuntimeOf is the runtime an agent or kind with own runs: its own, or the
// project's, or claude.
func (f *Formation) RuntimeOf(own string) string {
	switch {
	case own != "":
		return own
	case f.Runtime != "":
		return f.Runtime
	}
	return "claude"
}

// checkRuntime is what is wrong with a runtime and a context, "" for nothing.
// 0 is an unset context.
func (f *Formation) checkRuntime(own string, context int) string {
	rt := f.RuntimeOf(own)
	if !slices.Contains(Runtimes, rt) {
		return fmt.Sprintf("runtime %q is not one of %s", rt, strings.Join(Runtimes, ", "))
	}
	if context != 0 && (context < MinContext || context > MaxContext) {
		return fmt.Sprintf("context %d is outside %d to %d, which Claude takes, so Claude would ignore it", context, MinContext, MaxContext)
	}
	return ""
}

// accountOK is an account's value: auto, or the label of a config home or a
// cswap account. Never a path or an email, which would put a person's name
// in the roster (R7).
var accountOK = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// MaxSummary is the longest summary check takes: one line a person reads at
// a glance, and that fits the brief's budget many times over.
const MaxSummary = 200

// checkSummary is what is wrong with a summary, "" for nothing. Unset is
// fine: the view then shows that none was written, never a guess.
func checkSummary(s string) string {
	switch {
	case s == "":
		return ""
	case strings.TrimSpace(s) != s:
		return "starts or ends with a space"
	case strings.ContainsAny(s, "\n\r\t"):
		return "is one line, and this one breaks"
	case len([]rune(s)) > MaxSummary:
		return fmt.Sprintf("is %d characters, and one line is at most %d", len([]rune(s)), MaxSummary)
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "holds a control character"
		}
	}
	return ""
}

func checkDuration(s string) error {
	if s == "" || s == Never {
		return nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return fmt.Errorf("%q is not a time like 30m or 2h, or never", s)
	}
	return nil
}

// DefaultHeldNoteTTL is how long a held note waits when the roster sets no
// held_note_ttl: a night's sleep, past which a note is more likely stale
// than wanted.
const DefaultHeldNoteTTL = 12 * time.Hour

// DefaultStandDownUnread is how long a stand-down request may sit unread by an
// idle agent before a park goes ahead: an idle agent takes no turn, so its
// hook reads nothing at all.
const DefaultStandDownUnread = 10 * time.Minute

// DefaultRunsWarnPerHour is the lines an hour of the ledger at which doctor
// calls it a loop and not a fleet: ten a minute, ten times what a quiet watch
// writes at its floor (#417).
const DefaultRunsWarnPerHour = 600

// DefaultTrustFolders is whether a start trusts its folders when skein.toml
// leaves trust_folders out: it does, since an unattended start that sits at a
// trust dialog waits for a person who is not there.
const DefaultTrustFolders = true

// Trusts is whether a start marks its folders trusted in its config home
// first: trust_folders, or DefaultTrustFolders.
func (f *Formation) Trusts() bool {
	if f.TrustFolders == nil {
		return DefaultTrustFolders
	}
	return *f.TrustFolders
}

// RunsWarnLimit is the lines an hour of the ledger that doctor warns above.
func (f *Formation) RunsWarnLimit() int {
	if f.RunsWarnPerHour > 0 {
		return f.RunsWarnPerHour
	}
	return DefaultRunsWarnPerHour
}

// StandDownUnreadLimit is that wait, and false for never.
func (f *Formation) StandDownUnreadLimit() (time.Duration, bool) {
	if f.StandDownUnreadAfter == "" {
		return DefaultStandDownUnread, true
	}
	return ParseDuration(f.StandDownUnreadAfter)
}

// HeldNoteLimit is how long a note may be held, and false for never.
func (f *Formation) HeldNoteLimit() (time.Duration, bool) {
	if f.HeldNoteTTL == "" {
		return DefaultHeldNoteTTL, true
	}
	return ParseDuration(f.HeldNoteTTL)
}

// A Talk is the roster's [talk] table: the focus the operator opens on an
// agent with /skein:focus, which keeps it "with you".
type Talk struct {
	// Window is how long /skein:focus holds the agent's parks, stand-downs
	// and notes when it names no length of its own: "" for DefaultTalkWindow,
	// "never" for no focus at all. It opens nothing by itself: no turn does,
	// only the operator's command.
	Window string `toml:"window"`
}

// DefaultTalkWindow is [talk] window unset.
const DefaultTalkWindow = 30 * time.Minute

// MaxTalkWindow is the longest a focus may be, [talk] window or a length
// typed after /skein:focus: a focus left on overnight would hold the
// fleet's parks and notes for as long.
const MaxTalkWindow = 8 * time.Hour

// TalkWindow is how long /skein:focus holds an agent when it names no length,
// and false for no focus at all.
func (f *Formation) TalkWindow() (time.Duration, bool) {
	if f.Talk == nil || f.Talk.Window == "" {
		return DefaultTalkWindow, true
	}
	return ParseDuration(f.Talk.Window)
}

// ParseDuration is s as a duration, and false for never or unset.
func ParseDuration(s string) (time.Duration, bool) {
	if s == "" || s == Never {
		return 0, false
	}
	d, err := time.ParseDuration(s)
	return d, err == nil && d > 0
}

// errAt is an error that names the file and, when known, the line.
func (f *Formation) errAt(line int, format string, a ...any) error {
	if line > 0 {
		return fmt.Errorf("%s:%d: %s", f.path, line, fmt.Sprintf(format, a...))
	}
	return fmt.Errorf("%s: %s", f.path, fmt.Sprintf(format, a...))
}

// line is the line of path in the file, or of the nearest parent it names,
// 0 when none.
func (f *Formation) line(path string) int { return LineOf(f.lines.keys, path) }

// agentLine is the line of key in Agents[i]'s entry or [[agent]] block, or
// of the entry or block when it has no such key; "" is the entry's own line.
func (f *Formation) agentLine(i int, key string) int {
	a := f.Agents[i]
	at := "agent[" + strconv.Itoa(i) + "]"
	if a.entry {
		at = "agents." + a.Name
	}
	if key != "" {
		at += "." + key
	}
	return f.line(at)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// RepoSettings is one [repos."owner/name"]: what skein does for that
// repository beyond cloning it (#3482).
type RepoSettings struct {
	// Hooks is how the repo's git hooks are switched on in the clones skein
	// makes of it (not every repo runs node): a folder of
	// the repo (.githooks), which skein arms from origin's default branch;
	// a hook manager of workspace.HookTools(), which installs its own hooks
	// and which skein only reads; or workspace.HooksNone. Unset, skein arms hooks or .githooks
	// where origin's default branch holds one.
	Hooks string `toml:"hooks"`
	// Rearm is whether each round, a start's or not, reads whether the
	// repo's main clone is still armed from origin's default branch and
	// arms it again where it is not: a bump of the pinned hatch on that
	// branch reads unarmed to every push until then. Unset is true; false
	// arms the clone only ahead of a start, as before.
	Rearm *bool `toml:"rearm"`
	// Setup is the repo's setup step: a command run in a new worktree and,
	// where it says so, when files it names change (setup.go). Unset, none.
	Setup *Setup `toml:"setup"`
}

// RepoRearms is repo's rearm setting: true unless set false.
func (f *Formation) RepoRearms(repo string) bool {
	r := f.Repos[repo].Rearm
	return r == nil || *r
}

// RepoHooks is repo's hooks setting: a folder, a tool, workspace.HooksNone,
// or "" for none set.
func (f *Formation) RepoHooks(repo string) string { return f.Repos[repo].Hooks }

// ClonesIn is AgentClones under d, as one iterator a reader of the clones
// is handed.
func (f *Formation) ClonesIn(d paths.Dirs) func(func(agent, repo, main, hooks string) bool) {
	return func(yield func(agent, repo, main, hooks string) bool) { f.AgentClones(d, yield) }
}

// AgentClones yields each agent whose folder skein makes from a repo's
// main clone, with the repo, the clone and the repo's hooks setting, for
// the clones whose hooks skein arms (#3482). An adopted folder is its
// own, and yields nothing.
func (f *Formation) AgentClones(d paths.Dirs, yield func(agent, repo, main, hooks string) bool) {
	for _, a := range f.Agents {
		if a.Repo == "" || a.Dir != "" {
			continue
		}
		main, err := f.CloneDir(d, a.Repo)
		if err == nil && !yield(a.Name, a.Repo, main, f.RepoHooks(a.Repo)) {
			return
		}
	}
}

// checkRepos is what is wrong with each [repos."owner/name"].
func (f *Formation) checkRepos() []error {
	var errs []error
	for _, repo := range slices.Sorted(maps.Keys(f.Repos)) {
		line := f.line("repos." + repo)
		if !IsRepo(repo) {
			errs = append(errs, f.errAt(line, "[repos.%q]: %q is not owner/name", repo, repo))
		}
		h := f.Repos[repo].Hooks
		if r := f.Repos[repo].Rearm; r != nil && *r && (h == workspace.HooksNone || slices.Contains(workspace.HookTools(), h)) {
			errs = append(errs, f.errAt(line, "[repos.%q] rearm = true arms nothing: hooks %q is not a folder skein arms", repo, h))
		}
		errs = append(errs, f.checkSetup(repo)...)
		if h == "" || h == workspace.HooksNone || slices.Contains(workspace.HookTools(), h) {
			continue
		}
		if !workspace.HooksFolder(h) {
			errs = append(errs, f.errAt(line, "[repos.%q] hooks %q is not %s, one of %s, or a folder of the repo: relative, clean, with / and no ..", repo, h, workspace.HooksNone, strings.Join(workspace.HookTools(), ", ")))
		}
	}
	return errs
}

// fileLines is where a TOML file's keys are, from one walk of go-toml's
// parser: keys, each key's dotted path to the line (from 1) that sets it;
// headers, the tables a [header] or [[header]] opens, to its line; and
// tables, the lines of keys each top-level table holds.
//
// A path is the keys joined with dots, as a person writes them: an [[x]]
// block's keys are x[0].k, x[1].k, in the file's order; every table a header
// or a dotted key opens has the line it is first opened on; a key inside an
// inline table has its own line. go-toml's parser package is unstable, and
// this walk is the one place skein reads it: keylines_test.go holds it.
type fileLines struct {
	keys, headers, tables map[string]int
	// at is the path of the key at each line and column, where go-toml's
	// errors point.
	at map[[2]int]string
}

// KeyLines maps each key's dotted path in src to the line that sets it, as
// fileLines says. A file the parser refuses gives the lines read before the
// fault: the decoder says where the fault is.
func KeyLines(src []byte) map[string]int { return readLines(src).keys }

// TableLines counts src's lines of keys by the top-level table they sit in:
// "defaults" for [defaults] and a dotted defaults.x, "agent" for every
// [[agent]] block, "" for nothing, since a bare key above the first table is
// counted under its own first part. A header is a line, and a value over
// several lines counts each line that is not blank or a comment.
func TableLines(src []byte) map[string]int { return readLines(src).tables }

// LineOf is the line of path in lines, or of the nearest parent it names, 0
// when none.
func LineOf(lines map[string]int, path string) int {
	for {
		if n, ok := lines[path]; ok {
			return n
		}
		i := strings.LastIndexAny(path, ".[")
		if i < 0 {
			return 0
		}
		path = path[:i]
	}
}

func readLines(src []byte) fileLines {
	out := fileLines{keys: map[string]int{}, headers: map[string]int{}, tables: map[string]int{}, at: map[[2]int]string{}}
	text := strings.Split(string(src), "\n")
	var p unstable.Parser
	p.Reset(src)
	table, top := "", ""
	arrays := map[string]int{}
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			parts := keyOf(&p, e)
			n := parts[0].line
			name := partNames(parts)
			out.opens(parts, "")
			if e.Kind == unstable.ArrayTable {
				i := arrays[name]
				arrays[name] = i + 1
				name += "[" + strconv.Itoa(i) + "]"
				out.set(name, n)
			}
			if _, ok := out.headers[name]; !ok {
				out.headers[name] = n
			}
			table, top = name, parts[0].name
			out.tables[top]++
		case unstable.KeyValue:
			parts := keyOf(&p, e)
			out.opens(parts, table)
			out.inline(&p, e.Value(), join(table, partNames(parts)))
			at := top
			if at == "" {
				at = parts[0].name
			}
			sh := p.Shape(e.Raw)
			out.tables[at] += setLines(text, sh.Start.Line, sh.End.Line)
		default: // a comment or a value: no table and no key of its own
		}
	}
	return out
}

// setLines is how many of text's lines from to through (1-based) set
// something: neither blank nor a comment.
func setLines(text []string, from, through int) int {
	n := 0
	for l := from; l <= through && l <= len(text); l++ {
		if t := strings.TrimSpace(text[l-1]); t != "" && t[0] != '#' {
			n++
		}
	}
	return n
}

// A keyPart is one part of a dotted key and where it starts.
type keyPart struct {
	name      string
	line, col int
}

// keyOf is the parts of e's key. A key has at least one.
func keyOf(p *unstable.Parser, e *unstable.Node) []keyPart {
	var parts []keyPart
	it := e.Key()
	for it.Next() {
		k := it.Node()
		at := p.Shape(k.Raw).Start
		parts = append(parts, keyPart{string(k.Data), at.Line, at.Column})
	}
	return parts
}

func partNames(parts []keyPart) string {
	s := make([]string, len(parts))
	for i, k := range parts {
		s[i] = k.name
	}
	return strings.Join(s, ".")
}

// opens sets the line of under's key parts, the first part's, and of each
// table they open, and where each part is.
func (l fileLines) opens(parts []keyPart, under string) {
	for i, k := range parts {
		path := join(under, partNames(parts[:i+1]))
		l.set(path, parts[0].line)
		l.at[[2]int{k.line, k.col}] = path
	}
}

// inline sets the lines of the keys of v, an inline table at path, and of
// the inline tables inside it.
func (l fileLines) inline(p *unstable.Parser, v *unstable.Node, path string) {
	if v.Kind != unstable.InlineTable {
		return
	}
	it := v.Children()
	for it.Next() {
		kv := it.Node()
		if kv.Kind != unstable.KeyValue {
			continue
		}
		parts := keyOf(p, kv)
		l.opens(parts, path)
		l.inline(p, kv.Value(), join(path, partNames(parts)))
	}
}

func (l fileLines) set(path string, n int) {
	if _, ok := l.keys[path]; !ok {
		l.keys[path] = n
	}
}

// sortedByLine are m's keys, the names of table's children, in the file's order.
func sortedByLine[V any](l fileLines, table string, m map[string]V) []string {
	out := sortedKeys(m)
	slices.SortStableFunc(out, func(a, b string) int { return l.keys[table+"."+a] - l.keys[table+"."+b] })
	return out
}

func join(table, key string) string {
	if table == "" {
		return key
	}
	return table + "." + key
}

// keyAt is the whole path of the key e points at, without an [[x]] block's
// index: go-toml's own leaves out an inline table's key (agents.moddel for
// agents.hub.moddel), so the walk's is taken where the two end in one key.
func (l fileLines) keyAt(e *toml.DecodeError) []string {
	k := e.Key()
	row, col := e.Position()
	path, ok := l.at[[2]int{row, col}]
	if !ok {
		return k
	}
	parts := strings.Split(arrayIndex.ReplaceAllString(path, ""), ".")
	if len(k) > 0 && parts[len(parts)-1] != k[len(k)-1] {
		return k
	}
	return parts
}

// arrayIndex is an [[x]] block's index in a path, x[0].
var arrayIndex = regexp.MustCompile(`\[\d+\]`)

// InChain is whether a message between a and b stays in a roster's chain of
// command: the same agent, the operator on either end, a lead and anyone
// under it at any depth, or two agents with one lead. An agent the roster
// does not declare is a person's shell or another project's, and no chain
// holds it (G-522).
func (f *Formation) InChain(a, b string) bool {
	if a == b || a == Operator || b == Operator {
		return true
	}
	x, okA := f.Agent(a)
	y, okB := f.Agent(b)
	if !okA || !okB {
		return false
	}
	if x.Parent() == y.Parent() {
		return true
	}
	return f.under(x, b) || f.under(y, a)
}

// InLane is whether a [lanes] entry holds both a and b, so they may message
// each other across teams.
func (f *Formation) InLane(a, b string) bool {
	if a == b {
		return false
	}
	for _, l := range f.Lanes {
		if slices.Contains(l, a) && slices.Contains(l, b) {
			return true
		}
	}
	return false
}

// under is whether the agent called lead is a's lead, or one of the leads above it.
func (f *Formation) under(a Agent, lead string) bool {
	for seen := 0; seen <= len(f.Agents); seen++ {
		if a.Parent() == lead {
			return true
		}
		p, ok := f.Agent(a.Parent())
		if !ok {
			return false
		}
		a = p
	}
	return false
}

// ownKeys is the keys of the TOML file at path, none where it can't be read.
func ownKeys(path string) map[string]any {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil // no reader wired reads nothing, as an unreadable file; config.Load refuses it
	}
	b, err := files.Read(path, maxFile)
	if err != nil {
		return nil
	}
	m := map[string]any{}
	if toml.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}
