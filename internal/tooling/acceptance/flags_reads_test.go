package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// readsFlagRows are the flags and variables of the commands that only read:
// status, the lists of agent, team and kind, report, usage, version, config show and diff, and check,
// each with its default and its effect, held through the binary in a folder and
// a home of its own. None writes a file, so none names one. A person's report
// or usage starts a stopped Engine, so those rows have one of their own, which
// is stopped with the row, or a skein alone, which has none to start.
// What differs between macOS and Linux is left out.
var readsFlagRows = []flagRow{
	{name: "status of a fleet at rest is one line and its start", engine: true, args: []string{"fleet", "show", "--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{"1 agent. Start them: skein fleet start tidy"}},
	{name: "status --json is the machine-readable form", args: []string{"fleet", "show", "--json"}, flags: []string{"--json"}, files: roster(),
		stdout: []string{`"schema": 1`, `"name": "builder"`}},
	{name: "status --format skein/v1 is the default JSON", args: []string{"fleet", "show", "--format", "skein/v1"}, flags: []string{"--format"}, files: roster(),
		stdout: []string{`"schema": 1`, `"agents"`}},
	{name: "status --format of another name is usage", args: []string{"fleet", "show", "--format", "nope"}, flags: []string{"--format"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{`--format "nope" is not one status prints: skein/v1`}},
	{name: "status --tree draws the reporting tree", args: []string{"agent"}, flags: []string{"agent"}, files: roster(),
		stdout: []string{"operator", "`- builder"}},
	{name: "status --others says there is no session it did not start", args: []string{"agent", "--unmanaged"}, flags: []string{"--unmanaged"}, files: roster(),
		stdout: []string{"no session here that skein did not start"}},

	{name: "agent list draws the reporting tree", args: []string{"agent", "list"}, flags: []string{"list"}, files: roster(),
		stdout: []string{"operator", "`- builder"}},
	{name: "agent list --json is the machine-readable form", args: []string{"agent", "list", "--json"}, flags: []string{"--json"}, files: roster(),
		stdout: []string{`"schema": 1`, `"name": "builder"`}},
	{name: "agent list --format skein/v1 is the default JSON", args: []string{"agent", "list", "--format", "skein/v1"}, flags: []string{"--format"}, files: roster(),
		stdout: []string{`"schema": 1`, `"agents"`}},
	{name: "agent list --unmanaged says there is no session it did not start", args: []string{"agent", "list", "--unmanaged"}, flags: []string{"--unmanaged"}, files: roster(),
		stdout: []string{"no session here that skein did not start"}},
	{name: "agent list --team shows that team alone", args: []string{"agent", "list", "--team", "shop"}, flags: []string{"--team"}, files: map[string]string{"skein.toml": teamRoster},
		stdout: []string{"boss", "maker"}},
	{name: "agent list --all-fleets says there is none on a new machine", args: []string{"agent", "list", "--all-fleets"}, flags: []string{"--all-fleets"},
		stdout: []string{"skein knows no fleet yet"}},
	{name: "agent list --nope is usage", args: []string{"agent", "list", "--nope"}, flags: []string{"--nope"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"unknown flag: --nope"}},
	{name: "team list says the roster has no teams", args: []string{"team", "list"}, flags: []string{"list"}, files: roster(),
		stdout: []string{"tidy has no teams"}},
	{name: "team list --json is the machine-readable form", args: []string{"team", "list", "--json"}, flags: []string{"--json"}, files: map[string]string{"skein.toml": teamRoster},
		stdout: []string{`"team": "shop"`, `"lead": "boss"`}},
	{name: "team list --nope is usage", args: []string{"team", "list", "--nope"}, flags: []string{"--nope"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"unknown flag: --nope"}},
	{name: "team show says its lead, its agents and its share", args: []string{"team", "show", "shop"}, flags: []string{"show"}, files: map[string]string{"skein.toml": teamRoster},
		stdout: []string{"shop  a team of tidy", "boss, maker", "100% of the cap: 3 of the 3 agents that may run at once"}},
	{name: "team show --json is the machine-readable form", args: []string{"team", "show", "shop", "--json"}, flags: []string{"--json"}, files: map[string]string{"skein.toml": teamRoster},
		stdout: []string{`"team": "shop"`, `"seats": 3`}},
	{name: "team show of no team ends usage", args: []string{"team", "show", "nope"}, flags: []string{"show"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{"tidy has no team called nope"}},
	{name: "kind list says each kind's agents", args: []string{"kind", "list"}, flags: []string{"list"}, files: roster(),
		stdout: []string{"skein's starter", "builder"}},
	{name: "kind list --json is the machine-readable form", args: []string{"kind", "list", "--json"}, flags: []string{"--json"}, files: roster(),
		stdout: []string{`"kind": "builder"`, `"agents": [`}},
	{name: "kind list --nope is usage", args: []string{"kind", "list", "--nope"}, flags: []string{"--nope"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"unknown flag: --nope"}},

	{name: "report summarises the night by default", engine: true, args: []string{"fleet", "report"}, flags: []string{"report"}, files: roster(),
		stdout: []string{"## Needs you", "## What E2E proved"}},
	{name: "report --json is the machine-readable form", engine: true, args: []string{"fleet", "report", "--json"}, flags: []string{"--json"}, files: roster(),
		stdout: []string{`"schema": 1`, `"needsYou"`}},
	{name: "report --since takes a duration", engine: true, args: []string{"fleet", "report", "--since", "12h"}, flags: []string{"--since"}, files: roster(),
		stdout: []string{"## Needs you"}},
	{name: "report --since takes a date and time", engine: true, args: []string{"fleet", "report", "--since", "2026-10-20T18:00"}, flags: []string{"--since"}, files: roster(),
		stdout: []string{"20 Oct 18:00"}},
	{name: "report --since of no time is usage", args: []string{"fleet", "report", "--since", "bogus"}, flags: []string{"--since"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{`--since "bogus" is not a time like 18:00, 12h or 2026-10-20T18:00`}},

	{name: "usage reads each agent's tokens, unread with no engine", alone: true, args: []string{"fleet", "usage", "--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{"tokens over the last 24h and 7d", "ceiling", "unread"}, stderr: []string{"tokens unread: skein-engine's rows"}},
	{name: "usage --json is the report", engine: true, args: []string{"fleet", "usage", "--json", "--file", "skein.toml"}, flags: []string{"--json"}, files: roster(),
		stdout: []string{`"day_window": "24h"`, `"week_window": "7d"`, `"day": {`, `"tokens": 0`}},

	{name: "version prints the version", args: []string{"version", "--file", "skein.toml"}, flags: []string{"--file"},
		stdout: []string{"skein  v"}},
	{name: "version --json is the machine-readable form", args: []string{"version", "--json"}, flags: []string{"--json"},
		stdout: []string{`"schema": 1`, `"version": "v`, `"commit"`}},

	{name: "config show prints the effective config", args: []string{"agent", "show", "builder", "--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{"builder  kind builder", "account"}},
	{name: "config show --json is the machine-readable form", args: []string{"agent", "show", "builder", "--json"}, flags: []string{"--json"}, files: roster(),
		stdout: []string{`"agent": "builder"`, `"hash"`}},
	{name: "config diff of an agent never started ends not ready", args: []string{"agent", "diff", "builder", "--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		code: ending.Code(ending.NotReady), stderr: []string{"nothing started it through skein yet"}},
	{name: "config diff --json says it is unread", args: []string{"agent", "diff", "builder", "--json"}, flags: []string{"--json"}, files: roster(),
		code: ending.Code(ending.NotReady), stdout: []string{`"result": "refused"`, `"diff": {`, `"unread"`, `"changes": []`}},

	{name: "check counts what the roster holds", args: []string{"fleet", "check", "--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{"ok  1 agent, 0 teams, 1 kind, depth 1"}},
}

// roster is the folder's skein.toml, tidy's one builder.
func roster() map[string]string { return map[string]string{"skein.toml": setupRoster} }

// readsEnvRows are SKEIN_FILE and SKEIN_FLEET on each reading command with a
// flag of its own to name (check has only --file, which would stand in for
// SKEIN_FILE). Five read the roster: SKEIN_FILE names it when the folder holds none, and a
// SKEIN_FLEET the registry does not hold is said and the run ends not ready when
// there is no roster in the folder to fall back on. The two that are not
// built, or read none, ignore both.
func readsEnvRows() []flagRow {
	readers := []struct {
		name string
		args []string
		flag string // a flag the command has, so each row names one
		word string // what the roster it read makes the command print
	}{
		{"fleet show", []string{"fleet", "show"}, "--json", `"project": "tidy"`},
		{"fleet report", []string{"fleet", "report"}, "--json", `"project": "tidy"`},
		{"agent show", []string{"agent", "show", "builder"}, "--json", `"project": "tidy"`},
		{"agent diff", []string{"agent", "diff", "builder"}, "--json", `"agent": "builder"`},
		{"fleet usage", []string{"fleet", "usage"}, "--json", `"project": "tidy"`},
	}
	var rows []flagRow
	for _, c := range readers {
		args := append(append([]string{}, c.args...), c.flag)
		// each has nothing to run on until a roster loads: not ready
		noRoster, word := ending.Code(ending.NotReady), "not ready"
		rows = append(rows,
			flagRow{name: c.name + " SKEIN_FILE names the roster", engine: c.name == "fleet report" || c.name == "fleet usage", args: args, flags: []string{c.flag},
				files: map[string]string{"other.toml": setupRoster}, env: map[string]string{"SKEIN_FILE": "other.toml"}, code: readsExit(c.name), stdout: []string{c.word}},
			flagRow{name: c.name + " SKEIN_FLEET of no project, and no roster, is " + word, args: args, flags: []string{c.flag},
				env: map[string]string{"SKEIN_FLEET": "ghost"}, code: noRoster, stderr: []string{"SKEIN_FLEET=ghost is not a registered fleet"}})
	}
	rows = append(rows,
		flagRow{name: "version ignores SKEIN_FLEET", args: []string{"version", "--json"}, flags: []string{"--json"},
			env: map[string]string{"SKEIN_FLEET": "ghost"}, stdout: []string{`"commit"`}})
	return rows
}

// readsExit is the code a reading command exits with on a roster that started
// nothing: agent diff has no start to compare, and says so, not ready.
func readsExit(name string) int {
	if name == "agent diff" {
		return ending.Code(ending.NotReady)
	}
	return 0
}

// The reading commands' flags and variables hold through the binary, in
// parallel.
//
// What it costs when this fails: a command thinned later changes a default or
// drops a flag, and a script reading status --json or report --json gets prose.
func TestTheReadingCommandsFlagsHoldAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, append(append([]flagRow{}, readsFlagRows...), readsEnvRows()...))
}

// check reads SKEIN_FILE and SKEIN_FLEET as the other reading commands
// do: SKEIN_FILE names the roster when the folder holds none, and a
// SKEIN_FLEET the registry does not hold is said, with no roster to fall
// back on, and ends failed, as check ends on any problem. Check has no flag
// but --file, which would stand in for SKEIN_FILE, so its rows are run here
// and not in the flag matrix, which wants a flag a row holds.
//
// What it costs when this fails: check reads another roster than the one
// the variable names, or passes a project nobody registered.
func TestCheckReadsTheRostersVariables(t *testing.T) {
	t.Parallel()
	for _, r := range []flagRow{
		{name: "check SKEIN_FILE names the roster", args: []string{"fleet", "check"},
			files: map[string]string{"other.toml": setupRoster}, env: map[string]string{"SKEIN_FILE": "other.toml"}, stdout: []string{"ok  1 agent"}},
		{name: "check SKEIN_FLEET of no project, and no roster, is failed", args: []string{"fleet", "check"},
			env: map[string]string{"SKEIN_FLEET": "ghost"}, code: ending.Code(ending.Failed), stderr: []string{"SKEIN_FLEET=ghost is not a registered fleet"}},
	} {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			if d := r.run(t, isolate.TempDir(t)); len(d) > 0 {
				t.Errorf("%s: %s", r.name, strings.Join(d, "\n"))
			}
		})
	}
}

// status draws no tree and lists no other sessions unless asked: both flags
// default to false, which a row that expects words cannot tell from true.
//
// What it costs when this fails: every status shows the tree and the foreign
// sessions, and a script that read the table finds its lines moved.
func TestStatusDrawsNoTreeAndListsNoOthersUnlessAsked(t *testing.T) {
	t.Parallel()
	_, run, _ := startMachine(t)
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 { // a fleet at rest has no table
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	r := run("fleet", "show")
	if r.Code != 0 || !strings.Contains(r.Out(), "context unread of") {
		t.Fatalf("status: exit %d, want 0 and the table:\n%s", r.Code, r.Out())
	}
	// the tree's top line is the operator alone; a warning may say the word too
	for l := range strings.SplitSeq(r.Out(), "\n") {
		if strings.TrimSpace(l) == "operator" {
			t.Errorf("status without its tree draws the tree's top line:\n%s", r.Out())
		}
	}
	for _, w := range []string{"`- builder", "no session here that skein did not start"} {
		if strings.Contains(r.Out(), w) {
			t.Errorf("status without its tree or --unmanaged prints %q:\n%s", w, r.Out())
		}
	}
}
