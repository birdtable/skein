package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// Test (26i, 6 Dec): a commit or a push from the clone keeps its results in a folder of
// its own. The push tier's reset emptied .tools/gate, which a parity run in the same clone was
// writing: e2e's push took parity's start note mid-run, `gate started parity` came back empty,
// the budget step printed hatch's usage, and the member read red on a clean run of 0
// differences. Each hook's line gives its task a SKEIN_GATE_DIR, as .goreleaser.yaml's hook
// does (hookout_test.go), so a tier's reset empties only its own folder.
//
// The drive writes a run's start note in the default folder and runs the reset the way a hook
// does, with the environment its line sets; the note must still be there. Without the
// assignment on the hook's line the reset empties the default folder and the note is gone.
//
// What it costs when this fails: a push or a commit during a gate run reds that run's member
// on a tree that is clean.
func TestAHookRunLeavesAnotherRunsResultsAlone(t *testing.T) {
	t.Parallel()
	for _, hook := range []string{"hooks/pre-commit", "hooks/pre-push"} {
		t.Run(filepath.Base(hook), func(t *testing.T) {
			t.Parallel()
			line := regexp.MustCompile(`(?m)-- env (SKEIN_GATE_DIR=\S+) go tool `).FindStringSubmatch(read(t, hook))
			var env []string
			if line != nil {
				env = []string{line[1]}
			}
			p := newPlant(t, spec{tasks: "  hook-reset:\n    cmds: [{task: reset}]\n"})
			note := filepath.Join(p.dir, ".tools", "gate", "parity.start")
			if err := os.MkdirAll(filepath.Dir(note), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(note, []byte("1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			out, code := task(t, p.dir, append(testkit.Clean(os.Environ()), env...), "hook-reset", "GATE="+filepath.ToSlash(p.gate), "PREBUILT=1")
			if code != 0 {
				t.Fatalf("the hook's reset under %v: exit %d\n%s", env, code, out)
			}
			if _, err := os.Stat(note); err != nil {
				t.Errorf("%s's reset (env %v) emptied the default results folder, where another run's start note was: %v; its line takes env SKEIN_GATE_DIR=<its own folder>", hook, env, err)
			}
			if line != nil && strings.TrimPrefix(line[1], "SKEIN_GATE_DIR=") == "gate" {
				t.Errorf("%s names the default folder", hook)
			}
		})
	}
}
