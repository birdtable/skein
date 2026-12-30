package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// check refuses a roster that still names its fleet by project, the key of
// before 0.6, on its line and naming the new key; the starter's own passes.
//
// What it costs when this fails: a fleet's check passes what every other
// command refuses, or every new roster is refused.
func TestCheckRefusesTheOldProjectKey(t *testing.T) { //nolint:paralleltest // serial: capture swaps the session
	for key, want := range map[string]int{"project": ending.Code(ending.Failed), "fleet": 0} {
		file := filepath.Join(isolate.TempDir(t), "skein.toml")
		body := key + " = \"tidy\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/tidy\" }\n"
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		out, code := capture(t, func() int { return Check(file) })
		if code != want || strings.Contains(out, "skein.toml:1: skein.toml's project: now fleet") != (want != 0) {
			t.Errorf("%s: check exits %d, want %d:\n%s", key, code, want, out)
		}
	}
}
