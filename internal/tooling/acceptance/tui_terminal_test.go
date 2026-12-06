package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein tui started without a terminal on its input or its output refuses as a usage
// error (2), says it needs a terminal, and draws nothing: no alternate screen.
//
// What it costs when this fails: `ssh box skein tui` run without -t, or skein tui in a
// pipe, starts a full-screen program on a stream nobody can see or quit.
func TestTuiNeedsTerminal(t *testing.T) {
	t.Parallel()
	r := clitest.RunStdin(t, isolate.TempDir(t), nil, "q\n", "tui")
	if r.Code != ending.Code(ending.Usage) {
		t.Errorf("tui without a terminal: exit %d, want %d:\n%s", r.Code, ending.Code(ending.Usage), r.Out())
	}
	if out := r.Out(); !strings.Contains(out, "draws on a terminal, and this is not one") {
		t.Errorf("tui does not say it needs a terminal:\n%s", out)
	}
	if strings.Contains(r.Stdout, "\x1b[?1049h") {
		t.Errorf("tui drew the alternate screen with no terminal:\n%q", r.Stdout)
	}
}
