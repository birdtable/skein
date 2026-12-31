package acceptance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Through the binary: in an agent's worktree, skein warm's dry run says
// it would run the repo's setup step under its job and runs nothing;
// warm runs it there, with its env, in the build job's slot, which the
// ledger's job taken line names as the agent's, and records the run; warm
// then reads it not due, --again reads a run due all the same, and a change
// to an input reads a run again.
//
// What it costs when this fails: a worktree's install is made without a
// plan, or is never read as current, and each seat installs again for
// inputs it already installed.
func TestWarmMakesAWorktreesSetupOutputsOnlyOnApply(t *testing.T) {
	t.Parallel()
	env, wt := dueSetup(t)
	caller := asCaller(env, "builder-2")
	dry := clitest.RunIn(t, wt, caller, "warm", "--dry-run")
	if !strings.Contains(dry.Out(), "in "+wt+" under skein job build with DEPS_DIR set") {
		t.Errorf("warm's dry run: exit %d\n%s", dry.Code, dry.Out())
	}
	if _, err := os.Stat(filepath.Join(wt, "vendor")); err == nil {
		t.Fatal("the dry run made vendor")
	}
	made := clitest.RunIn(t, wt, caller, "warm")
	if made.Code != 0 || !strings.Contains(made.Out(), "it has not run in this worktree") {
		t.Errorf("warm: exit %d\n%s", made.Code, made.Out())
	}
	if info, err := os.Stat(filepath.Join(wt, "vendor")); err != nil || !info.IsDir() {
		t.Fatalf("warm made no vendor: %v", err)
	}
	taken := 0
	for raw := range strings.SplitSeq(strings.TrimSpace(enginetest.Ledger(t, env, "acme")), "\n") {
		var l ledger.Line
		if json.Unmarshal([]byte(raw), &l) == nil && l.Action == ledger.JobTaken && l.Take != nil && l.Take.Job == "build" && l.By == "builder-2" {
			taken++
		}
	}
	if taken != 1 {
		t.Errorf("the setup run took the build slot %d times in the ledger, want once", taken)
	}
	if again := clitest.RunIn(t, wt, caller, "warm", "--dry-run"); again.Code != 0 || !strings.Contains(again.Out(), "is not due") {
		t.Errorf("warm after its run: exit %d\n%s", again.Code, again.Out())
	}
	if asked := clitest.RunIn(t, wt, caller, "warm", "--again", "--dry-run"); asked.Code != 0 || !strings.Contains(asked.Out(), "under skein job build with DEPS_DIR set: asked again") {
		t.Errorf("warm --again after its run: exit %d\n%s", asked.Code, asked.Out())
	}
	if err := os.WriteFile(filepath.Join(wt, "deps.lock"), []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if moved := clitest.RunIn(t, wt, caller, "warm", "--dry-run"); !strings.Contains(moved.Out(), "its inputs changed (deps.lock)") {
		t.Errorf("warm after an input changed: exit %d\n%s", moved.Code, moved.Out())
	}
}

// Through the binary: warm --apply --again, the line a 0.6 Engine still up
// after an update runs beside a session it starts, runs the setup step, and
// --apply on any other line of warm is refused and runs nothing.
//
// What it costs when this fails: an agent started as skein is updated waits
// on a setup step that nobody runs.
func TestWarmTakesTheLineOfAnEngineOfTheReleaseBefore(t *testing.T) {
	t.Parallel()
	env, wt := dueSetup(t)
	made := func() bool {
		_, err := os.Stat(filepath.Join(wt, "vendor"))
		return err == nil
	}
	caller := asCaller(env, "builder-2")
	for _, line := range [][]string{{"warm", "--apply"}, {"warm", "--apply", "--again", "--dry-run"}} {
		if r := clitest.RunIn(t, wt, caller, line...); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "--apply is gone") || made() {
			t.Errorf("skein %s: exit %d, ran the step %t:\n%s", strings.Join(line, " "), r.Code, made(), r.Out())
		}
	}
	if r := clitest.RunIn(t, wt, caller, "warm", "--apply", "--again"); r.Code != 0 || !made() {
		t.Errorf("a 0.6 Engine's line: exit %d, ran the step %t:\n%s", r.Code, made(), r.Out())
	}
}

// dueSetup is a fleet whose builder-2 has a repo with a setup step that makes
// vendor, and builder-2's worktree, where it has never run.
func dueSetup(t *testing.T) (env map[string]string, wt string) {
	t.Helper()
	_, env, _ = grown(t)
	mt := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	_ = os.MkdirAll(filepath.Dir(mt), 0o700)
	_ = os.WriteFile(mt, enginetest.Machine("[jobs.build]\nslots = 1\n"), 0o600)
	fleet := isolate.TempDir(t)
	roster := "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n" +
		"[agents]\nbuilder-2 = { kind = \"builder\", repo = \"acme/shop\" }\n" +
		"[repos.\"acme/shop\".setup]\nrun = [\"sh\", \"-c\", \"mkdir \\\"$DEPS_DIR\\\"\"]\njob = \"build\"\nwhen = [\"create\", \"change\"]\ninputs = [\"deps.lock\"]\nenv = { DEPS_DIR = \"vendor\" }\n"
	if err := os.WriteFile(filepath.Join(fleet, "skein.toml"), []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	enginetest.Register(t, env, "acme", filepath.Join(fleet, "skein.toml"))
	wt = isolate.TempDir(t)
	if err := os.Mkdir(filepath.Join(wt, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "deps.lock"), []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	return env, wt
}
