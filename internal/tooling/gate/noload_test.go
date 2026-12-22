package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An overrun on a system that keeps no load average is said and not judged: no
// load can excuse it there, and a busy machine would refuse every commit. One
// judged against a known load is red, and so is a member that found a fault.
//
// What it costs when this fails: a commit is refused for the machine's load, or
// a member's finding passes under it.
func TestAnOverrunWithNoLoadAverageIsNotJudged(t *testing.T) {
	t.Parallel()
	const noLoad = "budget: load unknown: load: no load average: unsupported operation: this system keeps no load average that this package reads\n"
	over := "budget: fmt took 3 s of 2 s\nhatch budget: fmt is over its budget\n"
	for name, c := range map[string]struct {
		rc, budget, says string
		code             int
	}{
		"no load":    {rc: "0", budget: over + noLoad + "exit 1\n", says: "ok, over budget, load unknown on this system, not judged"},
		"known load": {rc: "0", budget: over + "budget: load 0.10\nexit 1\n", says: "red: over its limit", code: 1},
		"a finding":  {rc: "1", budget: over + noLoad + "exit 1\n", says: "red: exit 1", code: 1},
		// hatch budget failing for something else is no overrun to forgive
		"no row": {rc: "0", budget: "hatch budget: no row fmt\n" + noLoad + "exit 1\n", says: "red: over its limit", code: 1},
	} {
		dir := isolate.TempDir(t)
		members := filepath.Join(dir, "members.yaml")
		for file, text := range map[string]string{
			"members.yaml": "format: 1\nmembers:\n  - {id: fmt, tier: pre-commit, kind: lint, run: fmt, cost: 1, os: [darwin], net: false}\n",
			"fmt.rc":       c.rc + "\n",
			"fmt.budget":   c.budget,
		} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var out, errs strings.Builder
		code := run([]string{"-out", dir, "-members", members, "judge", "fmt"}, &out, &errs)
		if code != c.code || !strings.Contains(out.String(), c.says) {
			t.Errorf("%s: judge exited %d and said %q %q, want %d and %q", name, code, out.String(), errs.String(), c.code, c.says)
		}
	}
}
