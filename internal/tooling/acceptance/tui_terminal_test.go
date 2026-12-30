package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein tui is an unknown command, a usage error (2) said on stderr, and draws
// nothing: no alternate screen.
//
// What it costs when this fails: `ssh box skein tui` starts a full-screen program.
func TestTuiIsUnknownAndDrawsNothing(t *testing.T) {
	t.Parallel()
	r := clitest.RunStdin(t, isolate.TempDir(t), nil, "q\n", "tui")
	if r.Code != ending.Code(ending.Usage) {
		t.Errorf("tui: exit %d, want %d:\n%s", r.Code, ending.Code(ending.Usage), r.Out())
	}
	if r.Stdout != "" || !strings.Contains(r.Stderr, `unknown command "tui" for "skein"`) {
		t.Errorf("tui is not refused on stderr alone as no command:\n%q", r.Out())
	}
	if strings.Contains(r.Stdout, "\x1b[?1049h") {
		t.Errorf("tui drew the alternate screen with no terminal:\n%q", r.Stdout)
	}
}
