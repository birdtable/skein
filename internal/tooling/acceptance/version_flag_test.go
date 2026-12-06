package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// `skein --version` is `skein version`: one line on stdout, exit 0, and
// nothing after it. It printed the version and then failed with "unknown
// flag: --version" (exit 64), so a script checking an install saw a failure.
//
// What it costs when this fails: an install check, or a version probe in a
// script, reads a good install as a broken one.
func TestVersionAsAFlagIsVersion(t *testing.T) {
	t.Parallel()
	want := clitest.Run(t, nil, "version")
	got := clitest.Run(t, nil, "--version")
	if got.Code != 0 || got.Stderr != "" || got.Stdout != want.Stdout || strings.Count(strings.TrimSpace(got.Stdout), "\n") != 0 {
		t.Errorf("--version: exit %d, stdout %q, stderr %q; version printed %q", got.Code, got.Stdout, got.Stderr, want.Stdout)
	}
}
