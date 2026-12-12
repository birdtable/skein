package warm_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/warm"
	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// aStep is a setup step that hashes deps.lock and keeps vendor.
func aStep() warm.Step {
	return warm.Step{Run: []string{"make", "deps"}, Inputs: []string{"deps.lock"}, Outputs: []string{"vendor"}, Job: "build"}
}

// worktree is a folder holding deps.lock with lock in it.
func worktree(t *testing.T, base, name, lock string) string {
	t.Helper()
	root := filepath.Join(base, name)
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "deps.lock"), []byte(lock), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// installer is a Runner that makes vendor/pkg in dir, counting its runs,
// and ends with code.
type installer struct {
	runs []string
	code int
}

func (i *installer) run(_ context.Context, dir, job string, argv []string) (int, error) {
	i.runs = append(i.runs, dir+" "+job+" "+strings.Join(argv, " "))
	if err := os.RemoveAll(filepath.Join(dir, "vendor")); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "vendor"), 0o750); err != nil {
		return 0, err
	}
	return i.code, os.WriteFile(filepath.Join(dir, "vendor", "pkg"), []byte("installed from "+dir), 0o600)
}

// A worktree's step runs under its job once per hash of its inputs: it is
// then current, and skein warm runs nothing, until the inputs change or an
// output is made again by hand. Each worktree runs its own step: none is
// copied from another. The step runs with the excluded paths set aside, so
// the worktree's cache in an output survives a step that empties it, and
// nothing the step made there replaces it.
//
// What it costs when this fails: every warm installs again for nothing, a
// worktree keeps an install from other inputs, or each install wipes the
// linter's cache in node_modules/.cache, as it did in a real gate.
func TestTheStepRunsOncePerHashAndKeepsTheExcludedCache(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	state := filepath.Join(base, "state")
	now := func() time.Time { return time.Date(2026, 12, 12, 21, 0, 0, 0, time.UTC) }
	step := aStep()
	step.Exclude = []string{"vendor/.cache"}
	in := &installer{}
	plan := func(root string) warm.Plan {
		t.Helper()
		p, err := warm.Decide(root, "acme/hq", filepath.Join(state, filepath.Base(root)+".json"), step, false)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := worktree(t, base, "a", "v1")
	cache := filepath.Join(a, "vendor", ".cache", "lint")
	if err := os.MkdirAll(filepath.Dir(cache), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := plan(a); p.What != warm.Run || !strings.Contains(p.Line(), "run make deps in "+a+" under skein job build") || !strings.Contains(p.Line(), "keeping vendor/.cache as they are") {
		t.Fatalf("a's first plan: %v %q", p.What, p.Line())
	}
	if _, err := warm.Apply(t.Context(), plan(a), in.run, now); err != nil || len(in.runs) != 1 || in.runs[0] != a+" build make deps" {
		t.Fatalf("a's run: %v, runs %q", err, in.runs)
	}
	if got, err := os.ReadFile(cache); err != nil || string(got) != "mine" {
		t.Errorf("a's cache after the step emptied vendor: %q %v", got, err)
	}
	if got, _ := os.ReadFile(filepath.Join(a, "vendor", "pkg")); string(got) != "installed from "+a {
		t.Errorf("a's vendor holds %q, want its own install", got)
	}
	if p := plan(a); p.What != warm.Current {
		t.Errorf("a after its run: %v, want current", p.What)
	}
	if _, err := warm.Apply(t.Context(), plan(a), in.run, now); err != nil || len(in.runs) != 1 {
		t.Errorf("a current ran its step again: %v, runs %q", err, in.runs)
	}
	if left, _ := filepath.Glob(filepath.Join(base, "*warm-aside*")); len(left) != 0 {
		t.Errorf("the aside folder is left: %v", left)
	}
	// a second worktree on the same inputs runs its own step
	b := worktree(t, base, "b", "v1")
	if p := plan(b); p.What != warm.Run {
		t.Fatalf("b on a's inputs: %v, want its own run", p.What)
	}
	// an install by hand makes vendor again: the record no longer holds
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(a, "vendor"), later, later); err != nil {
		t.Fatal(err)
	}
	if p := plan(a); p.What == warm.Current {
		t.Error("a's vendor made again by hand still reads current")
	}
	// new inputs are a new hash
	if err := os.WriteFile(filepath.Join(a, "deps.lock"), []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := plan(a); p.What != warm.Run {
		t.Errorf("a on new inputs: %v, want a run", p.What)
	}
}

// The brief's setup line says what skein warm would do in the agent's
// worktree while its outputs are not current, and nothing once they are,
// or where its inputs can't be read.
//
// What it costs when this fails: a fresh seat installs by hand and is
// never held to its inputs, or every brief spends a line on a worktree
// that needs nothing.
func TestTheBriefSaysWhatWarmWouldDoUntilTheOutputsAreCurrent(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	d := paths.Dirs{State: filepath.Join(base, "state")}
	root := worktree(t, base, "wt", "v1")
	seat := warm.Seat{Dirs: d, Project: "acme", Agent: "builder-2", Repo: "acme/hq"}
	need := warm.Need(seat, root, aStep())
	if !strings.Contains(need, "vendor is not current for its inputs (deps.lock)") || !strings.Contains(need, "run skein warm --apply: it will run make deps in "+root+" under skein job build") {
		t.Errorf("before warm: %q", need)
	}
	agentDir, err := d.Agent("acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	p, err := warm.Decide(root, "acme/hq", warmed.RecordFile(agentDir, "acme/hq"), aStep(), false)
	if err != nil {
		t.Fatal(err)
	}
	in := &installer{}
	if _, err := warm.Apply(t.Context(), p, in.run, time.Now); err != nil {
		t.Fatal(err)
	}
	if need := warm.Need(seat, root, aStep()); need != "" {
		t.Errorf("after warm: %q", need)
	}
	if need := warm.Need(seat, filepath.Join(base, "none"), aStep()); need != "" {
		t.Errorf("with no inputs: %q", need)
	}
}

// A missing input is named, and a step that fails keeps no record.
//
// What it costs when this fails: a worktree keeps an install from inputs
// it could not read, or a failed install reads current.
func TestAMissingInputIsNamedAndAFailedStepKeepsNoRecord(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	state := filepath.Join(base, "state")
	now := func() time.Time { return time.Date(2026, 12, 12, 21, 0, 0, 0, time.UTC) }
	plan := func(root string) warm.Plan {
		t.Helper()
		p, err := warm.Decide(root, "acme/hq", filepath.Join(state, filepath.Base(root)+".json"), aStep(), false)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	e := filepath.Join(base, "e")
	if err := os.MkdirAll(e, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := warm.Decide(e, "acme/hq", filepath.Join(state, "e.json"), aStep(), false); err == nil || !strings.Contains(err.Error(), "input deps.lock") {
		t.Errorf("e with no deps.lock: %v", err)
	}
	f := worktree(t, base, "f", "v3")
	failing := &installer{code: 1}
	if _, err := warm.Apply(t.Context(), plan(f), failing.run, now); err == nil || !strings.Contains(err.Error(), "make deps ended 1") {
		t.Errorf("f's failing step: %v", err)
	}
	if _, ok, _ := warmed.Read(filepath.Join(state, "f.json")); ok {
		t.Error("a failed step left a record")
	}
}
