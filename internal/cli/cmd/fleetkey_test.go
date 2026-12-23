package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// check passes a roster that still names its fleet by project, the key of
// before 0.6, and warns of it on its line, naming the new key; the starter's
// own key is not warned of.
//
// What it costs when this fails: a fleet meets the refusal in 0.7 with no
// word of it before, or every new roster is warned of.
func TestCheckWarnsOfTheOldProjectKey(t *testing.T) { //nolint:paralleltest // serial: capture swaps the session
	for key, warned := range map[string]bool{"project": true, "fleet": false} {
		file := filepath.Join(t.TempDir(), "skein.toml")
		body := key + " = \"tidy\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/tidy\" }\n"
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		out, code := capture(t, func() int { return Check(file) })
		if code != 0 || strings.Contains(out, "skein.toml:1: skein.toml's project: now fleet, refused from v0.7") != warned {
			t.Errorf("%s: check exits %d, want 0 and warned %v:\n%s", key, code, warned, out)
		}
	}
}
