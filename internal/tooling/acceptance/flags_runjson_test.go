package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// runJSONFlagRows are the commands whose --json is the run as one object,
// each in a folder with no roster: init's dry run says what it would write,
// and the rest that there is no roster to read. Over a skein.toml that is there
// init sets the machine up for it, so one that does not load ends it.
var runJSONFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed table the tests read
	{name: "init --json says what it would write", args: []string{"fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--json", "--dry-run"}, flags: []string{"--json"},
		stdout: []string{`"dry_run": true`, `"error": null`, "skein.toml", `"word": "done"`}},
	{name: "init --json over a skein.toml that does not load is not ready", args: []string{"fleet", "init", "--json", "--dry-run"}, flags: []string{"--json"},
		files: map[string]string{"skein.toml": "kept\n"}, code: ending.Code(ending.NotReady), stdout: []string{`"changes": []`, `"reason": "not_ready"`}},
	{name: "assign --json says it is not built", args: []string{"assign", "builder-1", "41", "--json", "--dry-run"}, flags: []string{"--json"},
		code: ending.Code(ending.Failed), stdout: []string{`"changes": []`, "skein assign is not built", `"reason": "failed"`}},
	runJSONRow("agent", "attach", "builder-1", "--json"),
	runJSONRow("prune", "--json", "--dry-run"),
	runJSONRow("warm", "--json", "--dry-run"),
}

// runJSONRow is the row of args, which reads a roster and finds none.
func runJSONRow(args ...string) flagRow {
	return flagRow{
		name: strings.Join(args, " ") + " with no roster answers one object", args: args, flags: []string{"--json"},
		code: ending.Code(ending.NotReady), stdout: []string{`"changes": []`, `"error": "no skein.toml in`, `"reason": "not_ready"`}, stderr: []string{"no skein.toml in"},
	}
}

// Each command whose --json is its run answers through the binary, in
// parallel.
//
// What it costs when this fails: a script that asks for the machine's form
// is told of an unknown flag, or reads a person's lines on stdout.
func TestACommandsRunIsAnsweredInJSON(t *testing.T) {
	t.Parallel()
	runFlagRows(t, runJSONFlagRows)
}
