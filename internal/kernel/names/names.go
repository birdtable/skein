// Package names holds every command's name, and nothing else.
//
// The names are noun first, as the operator approved them on 2026-12-10: a
// value is the whole of what is typed after skein, "agent start". A rename is
// still one line here: the command tree, the help, the hints commands print
// and the tests all take the name from this package, and text names a command
// as {key}, which Expand fills in. The name it had before goes in
// kernel/retired, which refuses it.
package names

import "strings"

// Tool is what the binary is called.
const Tool = "skein"

// The nouns, each a command of its own: one that names many things lists
// them, and the Engine, which is one, says its state.
const (
	Fleet  = "fleet"
	Team   = "team"
	Agent  = "agent"
	Kind   = "kind"
	Engine = "engine"
	Data   = "data"
	Job    = "job"
	CI     = "ci" // hidden: what an agent asks of a repo's CI runs
)

// The commands, keyed by what each does. The values are what is typed.
//
//nolint:gochecknoglobals // the commands' names, which a test renames to hold that one line does
var (
	Init     = "fleet init"    // a new fleet's skein.toml, or this machine made ready for the one that is there
	Up       = "fleet start"   // reconcile: start what is missing or crashed, stand down the idle (G-090)
	Down     = "fleet stop"    // take the fleet off the Engine, and stand every agent down
	Fleets   = "fleet list"    // the fleets skein knows (#185)
	Forget   = "fleet remove"  // drop a fleet from that list, its files kept
	Overview = "fleet show"    // the fleet's agents and their states, in the roster's order
	Check    = "fleet check"   // check skein.toml, its tree, and the old names in its files
	Report   = "fleet report"  // the morning report: what needs you, what was proven, the night's failures
	Usage    = "fleet usage"   // tokens against budget
	History  = "fleet history" // the fleet's ledger, as the Engine keeps it: --check checks it chain by chain

	Promote  = "team update" // the agents on no team become a team under a new lead, or a team changes its lead
	TeamShow = "team show"   // one team: its lead, its agents, its share and what that is of the cap

	Status = Agent          // every agent and its state, as the reporting tree
	Show   = "agent show"   // its status, its effective config with each value's source, and the last its session did
	Diff   = "agent diff"   // the config against what the agent started with
	Floor  = "agent brief"  // the brief a start gives an agent, or with --size its start context, by part
	Add    = "agent add"    // add an agent to the roster
	Adopt  = "agent import" // an ad-hoc session into the roster, its conversation kept
	Remove = "agent remove" // downsize: an agent out of the roster, after its stand-down
	Rename = "agent rename" // an agent under another name, after its stand-down (#289)
	Update = "agent update" // who an agent reports to
	Start  = "agent start"  // start one declared agent
	Stop   = "agent stop"   // stand an agent or a team down
	Park   = "agent pause"  // close an idle agent at its prompt, no stand-down, to resume
	Open   = "agent attach" // a person taken into an agent's session, or the line that opens it
	Send   = "agent send"   // a note to an agent through skein, waking it if it sleeps; --held delivers the ones that wait
	Run    = "agent run"    // a throwaway instance of a kind

	KindShow = "kind show" // the effective config an instance of a kind gets

	Backup  = "data backup"  // the machine's and the fleets' databases backed up
	Restore = "data restore" // a database restored from a backup
	Export  = "data export"  // a fleet's database written to Parquet

	EngineStatus  = "engine status"  // the Engine's state, as engine alone
	EngineStart   = "engine start"   // the Engine, started through the service manager
	EngineStop    = "engine stop"    // the Engine, stopped until it is started
	EngineRestart = "engine restart" // the Engine, stopped and started again
	EngineLogs    = "engine logs"    // the end of the Engine's log
	EngineProfile = "engine profile" // what the Engine spends its CPU and memory on
	EngineEnable  = "engine enable"  // the Engine starts at login
	EngineDisable = "engine disable" // it does not

	Assign  = "assign"  // hidden until it is built: record what an agent is assigned
	Prune   = "prune"   // the agents' folders that may go: old scratch and orphans
	Doctor  = "doctor"  // what is missing, and the line to paste
	Hook    = "hook"    // hidden: the hook entrypoint a runtime runs
	Confine = "confine" // hidden: the step skein job runs a command through, which sets the block of its signals
	Warm    = "warm"    // a repo's setup step, run in a worktree where it is due
	Version = "version" // this build
	Proven  = "proven"  // hidden: whether the run logs hold a proof of a tree, which the pre-push hook asks
	Forge   = "forge"   // hidden: the forge program's shim on an agent's PATH, which counts each call
	CIWait  = "ci wait" // hidden: how CI runs ended, read at a pace every fleet's shared quota bears
	Log     = "log"     // your team's run log; engine logs is the Engine's own
)

// The words under a noun that no command above is.
const (
	List      = "list"    // a noun's own list, said in full
	EngineLog = "log"     // engine log: the older name of engine logs
	Now       = "now"     // log now
	JobStop   = "stop"    // job stop
	JobRuns   = "history" // job history
)

// The verbs the record, a plan and the Engine's own messages hold. They are
// what was written before the names were noun first, and a row of last month
// reads as one of today, so a rename of a command changes none of them.
const (
	VerbPlan    = "plan"
	VerbUp      = "up"
	VerbStart   = "start"
	VerbStop    = "stop"
	VerbPark    = "park"
	VerbRelease = "release"
	VerbSend    = "send"
	VerbRun     = "run"
	VerbRemove  = "remove"
	VerbJob     = "job"
	VerbLog     = "log"
	// VerbStopAll is a stop of the whole fleet.
	VerbStopAll = VerbStop + " --all"
)

// FromVerb is a command line the record holds, "stop builder-2", as it is
// typed now. A line whose verb is none of the record's stays as it is.
func FromVerb(line string) string {
	if line == VerbStopAll {
		return Down
	}
	verb, rest, more := strings.Cut(line, " ")
	now, ok := map[string]string{VerbPlan: Up + " -n", VerbUp: Up, VerbStart: Start, VerbStop: Stop, VerbPark: Park,
		VerbRelease: Send + " --held", VerbSend: Send, VerbRun: Run, VerbRemove: Remove}[verb]
	if !ok {
		return line
	}
	if more {
		return now + " " + rest
	}
	return now
}

// Argv is command as the words a program types after skein, then more.
func Argv(command string, more ...string) []string {
	return append(strings.Fields(command), more...)
}

// Last is the last word of command, which is what its noun calls it.
func Last(command string) string {
	return command[strings.LastIndex(command, " ")+1:]
}

// byKey is what Expand reads. A key is the command's own default name, so it
// stays put when a value above changes.
func byKey() map[string]string {
	return map[string]string{
		"init": Init, "up": Up, "down": Down, "fleets": Fleets, "forget": Forget, "overview": Overview, "check": Check,
		"report": Report, "usage": Usage, "history": History, "team": Promote, "teamshow": TeamShow,
		"status": Status, "show": Show, "diff": Diff, "floor": Floor, "add": Add, "adopt": Adopt, "remove": Remove, "rename": Rename, "update": Update,
		"start": Start, "stop": Stop, "park": Park, "open": Open, "send": Send, "run": Run, "kindshow": KindShow,
		"backup": Backup, "restore": Restore, "export": Export, "data": Data,
		"engine": Engine, "restart": EngineRestart,
		"assign": Assign, "prune": Prune, "doctor": Doctor, "hook": Hook, "job": Job, "confine": Confine, "warm": Warm,
		"version": Version, "proven": Proven, "forge": Forge, "ciwait": CIWait, "log": Log,
	}
}

// Expand fills in every {key} in s with that command's name. A brace that
// names no command is left as it is.
func Expand(s string) string {
	if !strings.Contains(s, "{") {
		return s
	}
	pairs := make([]string, 0, 100)
	for k, v := range byKey() {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// Commands is every command as it is typed, the Engine's among them.
func Commands() []string {
	out := []string{Fleet, EngineStatus, EngineStart, EngineStop, EngineLogs, EngineProfile, EngineEnable, EngineDisable}
	for _, v := range byKey() {
		out = append(out, v)
	}
	return out
}

// Typed is the command words start with, the longest there is, "" for none.
// words are what followed skein, without the flags before the command.
func Typed(words []string) string {
	best := ""
	for _, c := range Commands() {
		if w := strings.Fields(c); len(c) > len(best) && len(words) >= len(w) && strings.Join(words[:len(w)], " ") == c {
			best = c
		}
	}
	return best
}

// Keys is every command's key, for the tests.
func Keys() []string {
	out := make([]string, 0, 50)
	for k := range byKey() {
		out = append(out, k)
	}
	return out
}
