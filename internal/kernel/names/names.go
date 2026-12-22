// Package names holds every command's name, and nothing else.
//
// The names were accepted on 2026-10-20. A rename is still one line
// here: the command tree, the help,
// the hints commands print and the tests all take the name from this
// package, and text names a command as {key}, which Expand fills in.
package names

import "strings"

// Tool is what the binary is called.
const Tool = "skein"

// The commands, keyed by what each does. The values are what is typed. Where
// the scaffold had another name, it is beside.
var (
	Init     = "init"     // write a starter skein.toml and run log
	Setup    = "setup"    // clone, the plugin, logins and trust, persistence. Was up and install
	Up       = "up"       // reconcile: start what is missing or crashed, stand down the idle (G-090). Was apply
	Down     = "down"     // boot the project's watch out of launchd, so it stops and stays stopped
	Plan     = "plan"     // the read-only diff; exit 2 when something differs
	Start    = "start"    // start one declared agent. Was spawn
	Run      = "run"      // a throwaway instance of a kind
	Stop     = "stop"     // stand an agent, a team or the fleet down
	Park     = "park"     // close an idle agent at its prompt, no stand-down, to resume
	Open     = "open"     // open an agent's session through the first opener that holds it
	Release  = "release"  // deliver the notes held for an agent, waking it if it sleeps
	Send     = "send"     // a note to an agent through skein, waking it if it sleeps
	Assign   = "assign"   // record what an agent is assigned
	Status   = "status"   // every agent and its state
	PS       = "ps"       // status's one alias
	Usage    = "usage"    // tokens against budget
	TUI      = "tui"      //nolint:gochecknoglobals // the terminal app, full screen until q: a command's name, here with the rest
	Check    = "check"    // check skein.toml and its tree. Was roster
	Config   = "config"   // an agent's effective config: show, diff (D27, D29)
	Add      = "add"      // add an agent to the roster (D30)
	Team     = "team"     // promote: the agents on no team become a team under a new lead (D30, decision 50)
	Adopt    = "adopt"    // an ad-hoc session into the roster, its conversation kept (D30, decision 50)
	Remove   = "remove"   // downsize: an agent out of the roster, after its stand-down (D30, decision 50)
	Rename   = "rename"   // an agent under another name, after its stand-down (#289)
	Prune    = "prune"    //nolint:gochecknoglobals // the agents' folders that may go: old scratch and orphans
	Doctor   = "doctor"   // what is missing, and the line to paste
	Projects = "projects" // the projects skein knows: list, add, forget (#185)
	Hook     = "hook"     // the hook entrypoint a runtime runs. Was brief
	Job      = "job"      // hold a machine-wide heavy-job slot for a command (D28)
	Confine  = "confine"  //nolint:gochecknoglobals // hidden: the step skein job runs a command through, which sets the block of its signals
	Warm     = "warm"     //nolint:gochecknoglobals // a command's name, here with the rest: a repo's setup step, run in a worktree where it is due
	List     = "list"     // hook list: what is passed where
	Floor    = "floor"    //nolint:gochecknoglobals // hook floor: an agent's start context, by part
	Show     = "show"     // config show: the effective config and each value's source
	Diff     = "diff"     // config diff: against what the agent started with
	Version  = "version"  // this build
	Report   = "report"   //nolint:gochecknoglobals // the morning report: what needs you, what was proven, the night's failures
	Proven   = "proven"   //nolint:gochecknoglobals // whether the run logs hold a proof of a tree: the pre-push hook asks it
	Verify   = "verify"   //nolint:gochecknoglobals // a fleet's ledger, as the Engine keeps it, checked chain by chain
	Data     = "data"     //nolint:gochecknoglobals // the record's health, and its backup, restore and export
	Backup   = "backup"   //nolint:gochecknoglobals // hidden while the Engine is: its databases backed up
	Restore  = "restore"  //nolint:gochecknoglobals // hidden while the Engine is: a fleet's database restored from a backup
	Forge    = "forge"    //nolint:gochecknoglobals // hidden: the forge program's shim on an agent's PATH, which counts each call
	Export   = "export"   //nolint:gochecknoglobals // hidden while the Engine is: a fleet's database written to Parquet
	Engine   = "engine"   //nolint:gochecknoglobals // the Engine, one per user; the login unit runs skein-engine
	Worker   = "worker"   //nolint:gochecknoglobals // engine worker: one fleet's rounds, as the Engine runs them in a process of its own
	Restart  = "restart"  //nolint:gochecknoglobals // engine restart: the Engine, stopped and started again
	Log      = "log"      //nolint:gochecknoglobals // log, and engine log: the older name of engine logs
	Logs     = "logs"     //nolint:gochecknoglobals // engine logs: the end of the Engine's log
	Enable   = "enable"   //nolint:gochecknoglobals // engine enable: the Engine starts at login
	Disable  = "disable"  //nolint:gochecknoglobals // engine disable: it does not
)

// byKey is what Expand reads. A key is the command's own default name, so it
// stays put when a value above changes.
func byKey() map[string]string {
	return map[string]string{
		"init": Init, "setup": Setup, "up": Up, "down": Down, "plan": Plan, "start": Start,
		"run": Run, "stop": Stop, "restart": Restart, "park": Park, "open": Open, "release": Release, "send": Send, "assign": Assign,
		"status": Status, "ps": PS, "usage": Usage, "tui": TUI, "check": Check,
		"doctor": Doctor, "projects": Projects, "hook": Hook, "version": Version, "config": Config, "add": Add, "report": Report, "proven": Proven,
		"team": Team, "adopt": Adopt, "remove": Remove, "rename": Rename, "prune": Prune, "job": Job, "warm": Warm, "forge": Forge, "confine": Confine,
		"engine": Engine, "log": Log, "verify": Verify, "backup": Backup, "export": Export, "data": Data,
		"restore": Restore,
	}
}

// Expand fills in every {key} in s with that command's name. A brace that
// names no command is left as it is.
func Expand(s string) string {
	if !strings.Contains(s, "{") {
		return s
	}
	pairs := make([]string, 0, 50)
	for k, v := range byKey() {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// Keys is every command's key, for the tests.
func Keys() []string {
	out := make([]string, 0, 25)
	for k := range byKey() {
		out = append(out, k)
	}
	return out
}
