package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// verifyRoster is the least roster skein verify reads: its project is whose
// ledger is checked.
const verifyRoster = "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"

// verifyFlagRows hold skein verify's flags on a machine where no skein-engine
// runs: each is taken, and the command ends not ready in words, writing nothing.
var verifyFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed table the tests read
	{name: "verify --machine with no Engine is not ready", args: []string{"verify", "--file", "skein.toml", "--machine", "box"},
		flags: []string{"--machine", "--file"}, files: map[string]string{"skein.toml": verifyRoster},
		code: ending.Code(ending.NotReady), stderr: []string{"skein-engine is not running, so acme's ledger can't be read"}},
	{name: "verify --json with no Engine is not ready, and prints no report", args: []string{"verify", "--file", "skein.toml", "--json"},
		flags: []string{"--json"}, files: map[string]string{"skein.toml": verifyRoster},
		code: ending.Code(ending.NotReady), stderr: []string{"skein-engine is not running, so acme's ledger can't be read"}},
}

// skein verify's flags hold through the binary.
//
// What it costs when this fails: a script that checks a ledger takes a flag
// refused, or an unread ledger, for a chain that holds.
func TestVerifyWithNoEngineIsNotReadyAsItsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, verifyFlagRows)
}
