package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// status --format takes skein/v1, which is what --json prints, and refuses any other name with
// the nearest one.
//
// What it costs when this fails: a typo in --format prints the default shape, and a script reads
// a document it did not ask for.
func TestStatusFormatTakesOnlySkeinV1(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun(), and envDirs sets the environment
	tidy := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(tidy, []byte(soloRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: tidy, Format: "skein/v2"}) })
	if code != ending.Code(ending.Usage) || !strings.Contains(out, "Did you mean skein/v1?") {
		t.Errorf("an unknown --format: exit %d:\n%s", code, out)
	}
	out, code = capture(t, func() int { return Status(envDirs(t), StatusOptions{File: tidy, Format: FormatSkein}) })
	if code != 0 || !strings.Contains(out, `"schema": 1`) {
		t.Errorf("--format skein/v1: exit %d:\n%s", code, out)
	}
}
