package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// verifyRoster is the least roster skein fleet history --check reads: its project is whose
// ledger is checked.
const verifyRoster = "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"

// verifyFlagRows hold skein fleet history --check's flags on a machine where no skein-engine
// runs: each is taken, and the command ends not ready in words, writing nothing.
var verifyFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed table the tests read
	{name: "verify --machine with no Engine is not ready", args: []string{"fleet", "history", "--check", "--file", "skein.toml", "--machine", "box"},
		flags: []string{"--check", "--machine", "--file"}, files: map[string]string{"skein.toml": verifyRoster},
		code: ending.Code(ending.NotReady), stderr: []string{"skein-engine is not running, so acme's history can't be read"}},
	{name: "verify --json with no Engine is not ready, and prints no report", args: []string{"fleet", "history", "--check", "--file", "skein.toml", "--json"},
		flags: []string{"--json"}, files: map[string]string{"skein.toml": verifyRoster},
		code: ending.Code(ending.NotReady), stderr: []string{"skein-engine is not running, so acme's history can't be read"}},
}

// skein fleet history --check's flags hold through the binary.
//
// What it costs when this fails: a script that checks a ledger takes a flag
// refused, or an unread ledger, for a chain that holds.
func TestVerifyWithNoEngineIsNotReadyAsItsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, verifyFlagRows)
}
