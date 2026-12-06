package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// provenTree is a tree hash no run log names: git's empty tree.
const provenTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// machineFlagRows are the flags and variables of the machine-side commands:
// doctor, projects add and forget, job, view, proven and the bare skein entry,
// each with its default and its effect, held through the binary in a folder and
// a home of its own. Each row is one run on a machine with no
// project registered, no [jobs] in machine.toml and no run log, so what needs
// more than that is held by a test of its own, named beside the row: a
// registered project forgotten (TestProjectsListsAddsForgetsAndNamesTheDeadOnes),
// a job's slots as JSON (TestJobListsEachRunsAgentPidGroupAndStart), the bare
// entry away from a project (the same projects test) and with no terminal
// (TestWithNoTerminalSkeinAsksNothing).
//
// Every view row is refused before the view listens: one that got past its
// checks would serve until it is stopped, or use a view already running on the
// machine's loopback port.
var machineFlagRows = []flagRow{
	// Only what every OS prints: the watch's line is launchd's, macOS's alone,
	// and TestUpWatchHandsTheWatchToLaunchdAndDownTakesItBack holds it there.
	{name: "doctor reads and says what it could not read, not ready", args: []string{"doctor"}, flags: []string{"doctor"}, files: roster(),
		code: ending.Code(ending.NotReady), stdout: []string{"index", "account guard"}},
	{name: "doctor --json is the machine-readable form", args: []string{"doctor", "--json"}, flags: []string{"--json"}, files: roster(),
		code: ending.Code(ending.NotReady), stdout: []string{`"schema": 1`, `"homes"`, `"builder"`}},
	{name: "doctor --rebuild-index says what it would rebuild and writes nothing", args: []string{"doctor", "--rebuild-index"}, flags: []string{"--rebuild-index"}, files: roster(),
		stdout: []string{"would rebuild", "the index", "dry run, nothing changed", "skein doctor --rebuild-index --apply"}},
	// A machine with nothing to read rebuilds an empty index.
	{name: "doctor --rebuild-index --apply rebuilds the index", args: []string{"doctor", "--rebuild-index", "--apply"}, flags: []string{"--rebuild-index", "--apply"}, files: roster(),
		stdout: []string{"rebuild    the index", "rebuilt the index: 0 transcripts"}},
	{name: "doctor --apply without --rebuild-index only reads", args: []string{"doctor", "--apply"}, flags: []string{"--apply"}, files: roster(),
		code: ending.Code(ending.NotReady), stdout: []string{"account guard"}},
	{name: "doctor SKEIN_FILE names the roster", args: []string{"doctor", "--json"}, flags: []string{"--json"},
		files: map[string]string{"other.toml": setupRoster}, env: map[string]string{"SKEIN_FILE": "other.toml"}, code: ending.Code(ending.NotReady), stdout: []string{`"builder"`}},
	// doctor reads the machine, so a project it is not given is no refusal:
	// with no roster it reads the homes and exits 0.
	{name: "doctor ignores SKEIN_PROJECT of no project", args: []string{"doctor", "--json"}, flags: []string{"--json"},
		env: map[string]string{"SKEIN_PROJECT": "ghost"}, stdout: []string{`"schema": 1`, `"homes"`}},

	{name: "projects lists none on a new machine", args: []string{"projects"}, flags: []string{"projects"},
		stdout: []string{"skein knows no project yet"}},
	{name: "projects add says what it would register and writes nothing", args: []string{"projects", "add", "tidy", "skein.toml"}, flags: []string{"add"}, files: roster(),
		stdout: []string{"would register", "dry run, nothing written", "skein projects add tidy skein.toml --apply"}},
	{name: "projects add --apply registers the roster outside its folder", args: []string{"projects", "add", "tidy", "skein.toml", "--apply"}, flags: []string{"--apply"}, files: roster(),
		stdout: []string{"registered tidy"}},
	{name: "projects add under a name the roster does not hold ends usage", args: []string{"projects", "add", "acme", "skein.toml", "--apply"}, flags: []string{"--apply"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{"names the project tidy, not acme"}},
	{name: "projects add of no roster is not ready", args: []string{"projects", "add", "tidy", "nope.toml"}, flags: []string{"add"},
		code: ending.Code(ending.NotReady), stderr: []string{"nope.toml does not exist"}},
	{name: "projects forget of no project ends usage", args: []string{"projects", "forget", "ghost"}, flags: []string{"forget"},
		code: ending.Code(ending.Usage), stdout: []string{"ghost is not a registered project"}},
	{name: "projects forget --apply of no project ends usage", args: []string{"projects", "forget", "ghost", "--apply"}, flags: []string{"--apply"},
		code: ending.Code(ending.Usage), stdout: []string{"ghost is not a registered project"}},

	{name: "job lists the slots, none without [jobs]", args: []string{"job"}, flags: []string{"job"},
		stdout: []string{"machine.toml has no [jobs]: nothing waits for a slot"}},
	{name: "job --json is the machine-readable form", args: []string{"job", "--json"}, flags: []string{"--json"},
		stdout: []string{`"jobs": {}`, `"schema": 1`}},
	{name: "job of a name machine.toml does not declare is usage", args: []string{"job", "heavy-test", "--", "true"}, flags: []string{"heavy-test", "--"},
		code: ending.Code(ending.Usage), stderr: []string{"machine.toml has no [jobs.heavy-test]"}},
	{name: "job stop with no job is refused", args: []string{"job", "stop"}, flags: []string{"stop"},
		code: ending.Code(ending.Refused), stdout: []string{"nothing to stop: machine.toml names no job"}},
	{name: "job stop --apply with no job is refused", args: []string{"job", "stop", "--apply"}, flags: []string{"--apply"},
		code: ending.Code(ending.Refused), stdout: []string{"nothing to stop: machine.toml names no job"}},

	{name: "view --addr that is not loopback is usage", args: []string{"view", "--addr", "0.0.0.0:7420"}, flags: []string{"--addr"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{"the view listens on loopback only", "0.0.0.0 is not loopback"}},
	{name: "view --addr that is not host:port is usage", args: []string{"view", "--addr", "nope"}, flags: []string{"--addr"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{`"nope" is not host:port`}},
	{name: "view --project of no project is usage", args: []string{"view", "--project", "ghost"}, flags: []string{"--project"},
		code: ending.Code(ending.Usage), stdout: []string{"ghost: not a registered project"}},
	{name: "view --all --project of no project is usage", args: []string{"view", "--all", "--project", "ghost"}, flags: []string{"--all", "--project"},
		code: ending.Code(ending.Usage), stdout: []string{"ghost: not a registered project"}},
	{name: "view --agent the roster does not declare is usage", args: []string{"view", "--agent", "ghost"}, flags: []string{"--agent"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{"tidy declares no agent called ghost"}},
	{name: "view --all --agent has no project for the agent, usage", args: []string{"view", "--all", "--agent", "builder"}, flags: []string{"--all", "--agent"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{"--agent needs its project"}},

	{name: "proven of a tree no run log names ends failed without [runs]", args: []string{"proven", provenTree}, flags: []string{"proven"}, files: roster(),
		code: ending.Code(ending.Failed), stdout: []string{"tree " + provenTree + " not shown proven: skein.toml has no [runs]"}},
	// The folder holds no skein.toml, so the words are other.toml's.
	{name: "proven --file reads that roster's run logs", args: []string{"proven", provenTree, "--file", "other.toml"}, flags: []string{"--file"},
		files: map[string]string{"other.toml": setupRoster}, code: ending.Code(ending.Failed), stdout: []string{"not shown proven: other.toml has no [runs]"}},
	{name: "proven with no roster is not ready", args: []string{"proven", provenTree}, flags: []string{"proven"},
		code: ending.Code(ending.NotReady), stderr: []string{"skein.toml"}},
	{name: "proven of no tree hash is usage", args: []string{"proven", "nothex"}, flags: []string{"proven"},
		code: ending.Code(ending.Usage), stderr: []string{`"nothex" is not a tree hash`}},

	{name: "bare skein with no terminal prints the help", args: []string{"--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{"USAGE", "COMMANDS"}},
	{name: "bare skein under SKEIN_AGENT prints the help and asks nothing", args: []string{"--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		env: map[string]string{"SKEIN_AGENT": "builder"}, stdout: []string{"USAGE", "COMMANDS"}},
	{name: "bare skein --project of no project is usage", args: []string{"--project", "ghost"}, flags: []string{"--project"},
		code: ending.Code(ending.Usage), stdout: []string{"ghost: not a registered project"}},
}

// The machine-side commands' flags and variables hold through the binary, in
// parallel.
//
// What it costs when this fails: a command thinned later changes a default or
// drops a flag, and doctor --json, job --json or proven's exit, which scripts
// and the pre-push hook read, change with nothing to say so.
func TestTheMachineCommandsFlagsHoldAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, machineFlagRows)
}
