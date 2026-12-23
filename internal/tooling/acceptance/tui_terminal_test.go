package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein tui refuses as a usage error (2), in one line of stdout naming bare skein, the
// reason line on stderr, and draws nothing: no alternate screen (the v0.5 renames).
//
// What it costs when this fails: `ssh box skein tui` starts a full-screen program,
// or a person is not told the app moved to bare skein.
func TestTuiNamesBareSkein(t *testing.T) {
	t.Parallel()
	r := clitest.RunStdin(t, isolate.TempDir(t), nil, "q\n", "tui")
	if r.Code != ending.Code(ending.Usage) {
		t.Errorf("tui: exit %d, want %d:\n%s", r.Code, ending.Code(ending.Usage), r.Out())
	}
	if out := r.Out(); !strings.Contains(out, "skein tui: gone in 0.6, skein alone opens the app") || strings.Count(strings.TrimSpace(r.Stdout), "\n") != 0 {
		t.Errorf("tui does not refuse in one line naming bare skein:\n%q", out)
	}
	if strings.Contains(r.Stdout, "\x1b[?1049h") {
		t.Errorf("tui drew the alternate screen with no terminal:\n%q", r.Stdout)
	}
}
