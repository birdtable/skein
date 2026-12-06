package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// tuiFlagRows hold skein tui's flags, the root's alone: off a terminal there is
// nothing to draw on, so it refuses as a usage error whatever roster it is
// pointed at, and reads none.
var tuiFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed table the tests read
	{name: "tui --file off a terminal is refused, its roster unread", args: []string{"tui", "--file", "skein.toml"}, flags: []string{"--file"},
		code: ending.Code(ending.Usage), stdout: []string{"skein tui draws on a terminal, and this is not one"}},
}

// skein tui's refusal off a terminal holds through the binary.
//
// What it costs when this fails: a script that runs skein tui in a pipe hangs
// on a screen nobody sees, or ends 0 having drawn nothing.
func TestTUIOffATerminalIsRefusedAsItsRowSays(t *testing.T) {
	t.Parallel()
	runFlagRows(t, tuiFlagRows)
}
