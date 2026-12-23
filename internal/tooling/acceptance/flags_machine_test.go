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
		code: ending.Code(ending.NotReady), stdout: []string{"machine.toml", "account guard"}},
	{name: "doctor --json is the machine-readable form", args: []string{"doctor", "--json"}, flags: []string{"--json"}, files: roster(),
		code: ending.Code(ending.NotReady), stdout: []string{`"schema": 1`, `"homes"`, `"builder"`}},
	{name: "doctor --apply is refused: doctor changes nothing", args: []string{"doctor", "--apply"}, flags: []string{"--apply"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"unknown flag: --apply"}},
	{name: "doctor SKEIN_FILE names the roster", args: []string{"doctor", "--json"}, flags: []string{"--json"},
		files: map[string]string{"other.toml": setupRoster}, env: map[string]string{"SKEIN_FILE": "other.toml"}, code: ending.Code(ending.NotReady), stdout: []string{`"builder"`}},
	// doctor reads the machine, so a project it is not given is no refusal:
	// with no roster it reads the homes and exits 0.
	{name: "doctor ignores SKEIN_FLEET of no project", args: []string{"doctor", "--json"}, flags: []string{"--json"},
		env: map[string]string{"SKEIN_FLEET": "ghost"}, stdout: []string{`"schema": 1`, `"homes"`}},

	{name: "fleet lists none on a new machine", args: []string{"fleet", "list"}, flags: []string{"list"},
		stdout: []string{"skein knows no project yet"}},
	{name: "init says what it would register and writes nothing", args: []string{"fleet", "init", ".", "--dry-run"}, flags: []string{"init"}, files: roster(),
		stdout: []string{"would register", "dry run, nothing written"}},
	{name: "init --apply registers the roster outside its folder", args: []string{"fleet", "init", ".", "--apply"}, flags: []string{"--apply"}, files: roster(), engine: true,
		stdout: []string{"register", "tidy"}},
	{name: "init takes one folder", args: []string{"fleet", "init", "tidy", "skein.toml", "--dry-run"}, flags: []string{"init"},
		code: ending.Code(ending.Usage), stderr: []string{"accepts at most 1 arg(s), received 2"}},
	{name: "fleet remove of no project ends usage", args: []string{"fleet", "remove", "ghost", "--dry-run"}, flags: []string{"remove"},
		code: ending.Code(ending.Usage), stdout: []string{"ghost is not a registered project"}},
	{name: "fleet remove --apply of no project ends usage", args: []string{"fleet", "remove", "ghost", "--yes"}, flags: []string{"--apply"},
		code: ending.Code(ending.Usage), stdout: []string{"ghost is not a registered project"}},

	{name: "job lists the slots, none without [jobs]", args: []string{"job"}, flags: []string{"job"},
		stdout: []string{"machine.toml has no [jobs]: nothing waits for a slot"}},
	{name: "job --json is the machine-readable form", args: []string{"job", "--json"}, flags: []string{"--json"},
		stdout: []string{`"jobs": {}`, `"schema": 1`}},
	{name: "job of a name machine.toml does not declare is usage", args: []string{"job", "heavy-test", "--", "true"}, flags: []string{"heavy-test", "--"},
		code: ending.Code(ending.Usage), stderr: []string{"machine.toml has no [jobs.heavy-test]"}},
	{name: "job stop with no job is refused", args: []string{"job", "stop", "--dry-run"}, flags: []string{"stop"},
		code: ending.Code(ending.Refused), stdout: []string{"nothing to stop: machine.toml names no job"}},
	{name: "job stop --apply with no job is refused", args: []string{"job", "stop", "--apply"}, flags: []string{"--apply"},
		code: ending.Code(ending.Refused), stdout: []string{"nothing to stop: machine.toml names no job"}},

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
	{name: "bare skein --fleet of no fleet is usage", args: []string{"--fleet", "ghost"}, flags: []string{"--fleet"},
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
