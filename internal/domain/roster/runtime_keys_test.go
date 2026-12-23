package roster_test

import (
	"fmt"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A runtime key set in [runtime.<name>] resolves at the project's, a kind's
// and an agent's level, the nearest winning, and its source is the block's
// own file and line.
//
// What it costs when this fails: a kind's or an agent's block is dropped and
// the agent runs on the project's value, or config show sends a person to
// the wrong line.
func TestRuntimeKeys(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{
		"skein.toml":            smallRoster + "[runtime.claude]\npermission_mode = \"plan\"\n",
		"kinds/orchestrator.md": "x\n",
		"kinds/builder.toml":    "[runtime.claude]\npermission_mode = \"acceptEdits\"\n",
		"agents/builder-3.toml": "[runtime.claude]\npermission_mode = \"dontAsk\"\n",
	})
	for name, want := range map[string]string{
		"hub":       "plan skein.toml:11",
		"builder-2": "acceptEdits kinds/builder.toml:2",
		"builder-3": "dontAsk agents/builder-3.toml:2",
	} {
		e := resolve(t, tr, name)
		src := e.Sources[roster.KeyMode]
		if len(src) != 1 || fmt.Sprintf("%s %s:%d", e.Mode, src[0].File, src[0].Line) != want {
			t.Errorf("%s: %q from %v, want %s", name, e.Mode, src, want)
		}
	}
}
