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
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// aStep is a setup step that runs on create and on a change of deps.lock.
func aStep() warm.Step {
	return warm.Step{Run: []string{"make", "deps"}, Job: "build", When: []string{"create", "change"}, Inputs: []string{"deps.lock"}, Env: map[string]string{"DEPS_STORE": "/srv/store"}}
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

// runner is a Runner that counts its runs, with what it was given, and
// ends with code.
type runner struct {
	runs []string
	code int
}

func (r *runner) run(_ context.Context, dir, job string, argv []string, env map[string]string) (int, error) {
	r.runs = append(r.runs, dir+" "+job+" "+strings.Join(argv, " ")+" DEPS_STORE="+env["DEPS_STORE"])
	return r.code, nil
}

// A step runs in a worktree it has never run in, under its job and with
// its env, and its run is recorded: it is then not due until its inputs
// change, where it runs on change, or its last run failed. A step that runs
// only on create is not due again when its inputs change.
//
// What it costs when this fails: every warm runs the install again for
// nothing, a worktree whose lock moved keeps the old install, or a failed
// install reads done.
func TestTheStepRunsOnCreateAndOnChangeAndRecordsEachRun(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	state := filepath.Join(base, "state")
	now := func() time.Time { return time.Date(2026, 12, 12, 21, 0, 0, 0, time.UTC) }
	r := &runner{}
	plan := func(root string, step warm.Step) warm.Plan {
		t.Helper()
		p, err := warm.Decide(root, "acme/hq", filepath.Join(state, filepath.Base(root)+".json"), step, false)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := worktree(t, base, "a", "v1")
	if p := plan(a, aStep()); p.What != warm.Run || !strings.Contains(p.Line(), "run make deps in "+a+" under skein job build with DEPS_STORE set: it has not run in this worktree") {
		t.Fatalf("a's first plan: %v %q", p.What, p.Line())
	}
	if _, err := warm.Apply(t.Context(), plan(a, aStep()), r.run, now, false); err != nil || len(r.runs) != 1 || r.runs[0] != a+" build make deps DEPS_STORE=/srv/store" {
		t.Fatalf("a's run: %v, runs %q", err, r.runs)
	}
	if p := plan(a, aStep()); p.What != warm.Current || !strings.Contains(p.Line(), "is not due: it ran at 2026-12-12T21:00:00Z and ended 0, for inputs") {
		t.Errorf("a after its run: %v %q", p.What, p.Line())
	}
	if _, err := warm.Apply(t.Context(), plan(a, aStep()), r.run, now, false); err != nil || len(r.runs) != 1 {
		t.Errorf("a, not due, ran again: %v, runs %q", err, r.runs)
	}
	if err := os.WriteFile(filepath.Join(a, "deps.lock"), []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := plan(a, aStep()); p.What != warm.Run || !strings.Contains(p.Why, "its inputs changed (deps.lock)") {
		t.Errorf("a on new inputs: %v %q", p.What, p.Why)
	}
	once := aStep()
	once.When = []string{"create"}
	if p := plan(a, once); p.What != warm.Current {
		t.Errorf("a step run on create alone is due on a change: %q", p.Why)
	}
	r.code = 2
	if _, err := warm.Apply(t.Context(), plan(a, aStep()), r.run, now, false); err == nil || !strings.Contains(err.Error(), "setup failed: make deps ended 2 in skein job build, run build@2026-12-12T21:00:00Z") {
		t.Errorf("a's failing run: %v", err)
	}
	if rec, ok, _ := warmed.Read(filepath.Join(state, "a.json")); !ok || rec.Code != 2 {
		t.Errorf("a failed run's record: %+v %v", rec, ok)
	}
	if p := plan(a, once); p.What != warm.Run || p.Why != "its last run ended 2" {
		t.Errorf("after a failed run: %v %q", p.What, p.Why)
	}
}

// The brief's setup line says the step is due in the agent's worktree and
// what skein warm would run, and nothing once it has run, or where its
// inputs can't be read.
//
// What it costs when this fails: a fresh seat starts its gate before its
// install, or every brief spends a line on a worktree that needs nothing.
func TestTheBriefSaysTheSetupStepIsDueUntilItRuns(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	d := paths.Dirs{State: filepath.Join(base, "state")}
	root := worktree(t, base, "wt", "v1")
	seat := warm.Seat{Dirs: d, Project: "acme", Agent: "builder-2", Repo: "acme/hq"}
	need := warm.Need(seat, root, aStep())
	if !strings.Contains(need, "the repo's setup step is due") || !strings.Contains(need, "run skein warm --apply: it will run make deps in "+root+" under skein job build") {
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
	if _, err := warm.Apply(t.Context(), p, (&runner{}).run, time.Now, false); err != nil {
		t.Fatal(err)
	}
	if need := warm.Need(seat, root, aStep()); need != "" {
		t.Errorf("after warm: %q", need)
	}
	if need := warm.Need(seat, filepath.Join(base, "none"), aStep()); need != "" {
		t.Errorf("with no inputs: %q", need)
	}
}

// A missing input is named, and nothing runs.
//
// What it costs when this fails: a step runs for inputs it could not read
// and records a hash of nothing.
func TestAMissingInputIsNamed(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	e := filepath.Join(base, "e")
	if err := os.MkdirAll(e, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := warm.Decide(e, "acme/hq", filepath.Join(base, "e.json"), aStep(), false); err == nil || !strings.Contains(err.Error(), "input deps.lock") {
		t.Errorf("e with no deps.lock: %v", err)
	}
}

// A run marked under way, as a start marks the one it runs beside its
// session, is what the brief says, and a second skein warm --apply is
// refused while it runs unless asked again.
//
// What it costs when this fails: an agent starts its gate on a half made
// install, or a second install runs over the first in one worktree.
func TestARunUnderWayIsSaidAndNotRunTwice(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	d := paths.Dirs{State: filepath.Join(base, "state")}
	root := worktree(t, base, "wt", "v1")
	seat := warm.Seat{Dirs: d, Project: "acme", Agent: "builder-2", Repo: "acme/hq"}
	agentDir, err := d.Agent("acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	record := warmed.RecordFile(agentDir, "acme/hq")
	at := func() time.Time { return time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC) }
	undo, err := warm.Marker(d, at)(workspace.Setup{Project: "acme", Agent: "builder-2", Repo: "acme/hq", Dir: root})
	if err != nil {
		t.Fatal(err)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	if _, on := warmed.Running(record); on {
		t.Fatal("an undone mark stands")
	}
	if _, err := warm.Marker(d, at)(workspace.Setup{Project: "acme", Agent: "builder-2", Repo: "acme/hq", Dir: root}); err != nil {
		t.Fatal(err)
	}
	if need := warm.Need(seat, root, aStep()); !strings.Contains(need, "the repo's setup step (make) is running in this worktree since 2026-12-12T22:00:00Z, under skein job build") {
		t.Errorf("the brief while it runs: %q", need)
	}
	p, err := warm.Decide(root, "acme/hq", record, aStep(), false)
	if err != nil {
		t.Fatal(err)
	}
	r := &runner{}
	if _, err := warm.Apply(t.Context(), p, r.run, time.Now, false); err == nil || !strings.Contains(err.Error(), "is running in this worktree since 2026-12-12T22:00:00Z") || len(r.runs) != 0 {
		t.Errorf("a second run: %v, runs %q", err, r.runs)
	}
	if _, err := warm.Apply(t.Context(), p, r.run, time.Now, true); err != nil || len(r.runs) != 1 {
		t.Errorf("a run asked again: %v, runs %q", err, r.runs)
	}
	if _, on := warmed.Running(record); on {
		t.Error("the mark outlived the run")
	}
}

// inbox is a spec.Inbox that keeps each note posted, by whom it is for.
type inbox struct{ notes []string }

func (i *inbox) Post(_, _, agent string, n spec.InboxNote) error {
	i.notes = append(i.notes, agent+": "+n.Text)
	return nil
}

func (*inbox) Pending(string, string, string) (int, error) { return 0, nil }

// A run that fails tells the agent and its lead at once, naming the run by
// its job and end, and its record is what the start's setup check reads:
// the failure until a run ends 0.
//
// What it costs when this fails: a seat whose install failed works on a
// broken tree with no one told, or its next start runs on it.
func TestAFailedRunTellsTheAgentAndItsLeadAndHoldsItsNextStart(t *testing.T) {
	t.Parallel()
	base := isolate.TempDir(t)
	d := paths.Dirs{State: filepath.Join(base, "state")}
	root := worktree(t, base, "wt", "v1")
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	in := &inbox{}
	seat := warm.Seat{Dirs: d, Project: "acme", Agent: "builder-2", Repo: "acme/hq", Lead: "hub", Inbox: in}
	p, err := warm.Here(seat, root, aStep(), false)
	if err != nil {
		t.Fatal(err)
	}
	at := func() time.Time { return time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC) }
	if _, err := warm.Apply(t.Context(), p, (&runner{code: 2}).run, at, false); err == nil {
		t.Fatal("a failed run was not said")
	}
	want := "setup failed: make deps ended 2 in skein job build, run build@2026-12-12T22:00:00Z, in " + root
	if len(in.notes) != 2 || !strings.HasPrefix(in.notes[0], "builder-2: "+want) || !strings.HasPrefix(in.notes[1], "hub: "+want) {
		t.Errorf("notes: %q", in.notes)
	}
	failed := warm.Failed(d)
	if why, err := failed("acme", "builder-2", "acme/hq", []string{"make", "deps"}); err != nil || !strings.Contains(why, "run build@2026-12-12T22:00:00Z") || !strings.Contains(why, "until a person runs skein warm --apply") {
		t.Errorf("the check's reading: %q %v", why, err)
	}
	p, _ = warm.Here(seat, root, aStep(), false)
	if _, err := warm.Apply(t.Context(), p, (&runner{}).run, at, false); err != nil {
		t.Fatal(err)
	}
	if why, err := failed("acme", "builder-2", "acme/hq", []string{"make", "deps"}); why != "" || err != nil {
		t.Errorf("after a run that ended 0: %q %v", why, err)
	}
}
