package acceptance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// The binary, as an agent: skein clear's dry run names what would go and
// removes nothing, writing no ledger line (R1); --apply removes the
// scratch's file and the worktree's untracked folder and writes one
// cleared line; a call naming a tracked file beside them is refused, exit
// 5, removes nothing and writes a clear refused line; outside an agent's
// session the command refuses.
//
// What it costs when this fails: a dry run removes an agent's files, a
// refusal removes the paths beside the refused one, or a removal leaves no
// trace in the ledger for the lead to read.
func TestClearRemovesAnAgentsOwnFilesOnlyOnApplyAndRefusesATrackedOne(t *testing.T) {
	t.Parallel()
	env, run, agents := startMachine(t)
	worktree := filepath.Join(agents, "builder")
	gittest.Write(t, worktree, map[string]string{"kept.go": "package kept\n"})
	gittest.Commit(t, worktree, "a tracked file")
	scratch := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder", "scratch")
	notes, build := filepath.Join(scratch, "notes.md"), filepath.Join(worktree, "build")
	for _, p := range []string{notes, filepath.Join(build, "out.bin")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if r := run("clear", notes); r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "not an agent's session") {
		t.Fatalf("clear outside an agent's session: exit %d:\n%s", r.Code, r.Out())
	}

	asAgent := maps.Clone(env)
	asAgent["SKEIN_PROJECT"], asAgent["SKEIN_AGENT"] = "tidy", "builder"
	clearAs := func(args ...string) clitest.Result {
		t.Helper()
		return clitest.RunIn(t, worktree, asAgent, append([]string{"clear"}, args...)...)
	}

	r := clearAs(notes, "build")
	if r.Code != 0 || !strings.Contains(r.Out(), "dry run, nothing removed") || !strings.Contains(r.Out(), "clear "+notes+" build --apply") {
		t.Fatalf("the dry run: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(notes); err != nil {
		t.Fatalf("the dry run removed the scratch's file: %v", err)
	}
	if led := enginetest.Ledger(t, env, "tidy"); strings.Contains(led, "clear") {
		t.Errorf("the dry run wrote the ledger:\n%s", led)
	}

	r = clearAs("kept.go", notes, "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "git tracks it") {
		t.Fatalf("a call naming a tracked file: exit %d, want refused naming it:\n%s", r.Code, r.Out())
	}
	for _, p := range []string{notes, filepath.Join(worktree, "kept.go")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a refused call removed %s: %v", p, err)
		}
	}
	if l, ok := ledgerLine(t, env, "builder", "clear refused"); !ok || !strings.Contains(l.Reason, "kept.go") {
		t.Errorf("the ledger's clear refused line: %+v (found %v), want it to name kept.go", l, ok)
	}

	r = clearAs(notes, "build", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "removed") {
		t.Fatalf("--apply: exit %d:\n%s", r.Code, r.Out())
	}
	for _, p := range []string{notes, build} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there after --apply: %v", p, err)
		}
	}
	n := 0
	for _, s := range ledgerLines(t, env) {
		if strings.Contains(s, `"action":"cleared"`) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d cleared lines in the ledger, want one", n)
	}
}
