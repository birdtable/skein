package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// tuiFlagRows hold skein tui's flags, the root's alone: it refuses as a usage
// error, naming bare skein, as every retired name does, whatever roster it is pointed at, and reads none.
var tuiFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed table the tests read
	{name: "tui --file is refused, naming bare skein, its roster unread", args: []string{"tui", "--file", "skein.toml"}, flags: []string{"--file"},
		code: ending.Code(ending.Usage), stdout: []string{"skein tui: gone in 0.6, skein alone opens the app"}},
	{name: "tui --json is refused as JSON, naming bare skein", args: []string{"tui", "--json"}, flags: []string{"--json"},
		code: ending.Code(ending.Usage), stdout: []string{`skein tui: gone in 0.6, skein alone opens the app`, `"reason": "renamed"`}},
}

// skein tui's refusal holds through the binary.
//
// What it costs when this fails: a script that still runs skein tui ends 0
// having done nothing, or opens a screen nobody asked for.
func TestTUIIsRefusedAsItsRowSays(t *testing.T) {
	t.Parallel()
	runFlagRows(t, tuiFlagRows)
}
