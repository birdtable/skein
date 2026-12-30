package gitread

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// newProcess empties what this process kept in memory, as the next command
// starts with none, and leaves what is on disk.
func newProcess() {
	tops = fingerprint.Kept[string, topRead]{}
	lags = fingerprint.Kept[string, Lag]{}
	defaults = fingerprint.Kept[string, defaultRead]{}
	onRefs = fingerprint.Kept[string, string]{}
	pointed = fingerprint.Kept[string, pointsRead]{}
	holds = fingerprint.Kept[string, spec.Worktree]{}
	diskHits.Store(0)
}

// keptOnDisk keeps the facts in a folder of the test's own.
func keptOnDisk(t *testing.T) (folder string) {
	t.Helper()
	folder = filepath.Join(isolate.TempDir(t), "git")
	KeepIn(folder, "v1.0.0")
	newProcess()
	t.Cleanup(func() { KeepIn("", ""); newProcess() })
	return folder
}

// facts are what status reads of a clone.
type facts struct {
	lag      Lag
	name, on string
	armed    bool
	where    string
}

// statusReads reads them as status does, and says how many ran git.
func statusReads(t *testing.T, arm ArmReads, clone string) (f facts, ran int64) {
	t.Helper()
	ctx := t.Context()
	ran = misses(func() {
		_, err := KeptToplevel(ctx, clone)
		must(t, err)
		f.lag, err = KeptLag(ctx, clone)
		must(t, err)
		f.name, _, err = arm.Default(ctx, clone)
		must(t, err)
		f.on, err = arm.HooksOnRef(ctx, clone, "refs/remotes/"+f.name, []string{"hooks", ".githooks"})
		must(t, err)
		f.armed, f.where, err = arm.PointsArmed(ctx, clone)
		must(t, err)
	})
	return f, ran
}

// A second process finds what the first read of a clone and starts no git,
// until a ref or the config moves; one another release kept, or a file it
// can't read, is git's to answer.
//
// What it costs when this fails: every skein agent of a fleet starts about
// four git processes a clone though nothing moved, over a second on a fleet
// of 35 clones; or it says what a clone was before its last fetch, or a
// new release reads an old one's file as zeros.
func TestANewProcessReadsAnUnmovedCloneWithoutGit(t *testing.T) { //nolint:paralleltest // serial: it empties and counts the process's kept git reads
	clone, move := refClone(t)
	gitIn(t, clone, "merge", "-q", "--ff-only", "origin/main") // in step, as a fleet's clones stand
	agedBack(t, clone)
	folder := keptOnDisk(t)
	arm := ArmReads{Home: isolate.TempDir(t)}
	plain := isolate.TempDir(t)
	agedBack(t, plain)
	noRepo := func() int64 {
		return misses(func() {
			if _, err := KeptToplevel(t.Context(), plain); !errors.Is(err, ErrNotARepo) {
				t.Errorf("a folder in no repository: %v", err)
			}
		})
	}
	noRepo()
	newProcess()
	if n := noRepo(); n != 0 {
		t.Errorf("a folder in no repository was asked of git %d times by the second process", n)
	}

	first, ran := statusReads(t, arm, clone)
	if ran != 5 || first.name != "origin/main" || first.on != "" {
		t.Fatalf("the first process: %+v, %d facts read with git, want 5", first, ran)
	}
	newProcess()
	if again, ran := statusReads(t, arm, clone); ran != 0 || again.name != first.name || again.where != first.where || again.lag.Default != "main" {
		t.Errorf("the second process: %+v, %d facts read with git, want none and %+v", again, ran, first)
	}

	KeepIn(folder, "v1.1.0")
	newProcess()
	if f, ran := statusReads(t, arm, clone); ran != 5 || f.name != first.name {
		t.Errorf("another release's process: %+v, %d facts read with git, want 5", f, ran)
	}
	newProcess()
	if _, ran := statusReads(t, arm, clone); ran != 0 {
		t.Errorf("that release's next process read %d facts with git, want none", ran)
	}

	move()
	newProcess()
	if f, ran := statusReads(t, arm, clone); ran == 0 || f.lag.Behind != 1 || f.on != "hooks" {
		t.Errorf("after a fetch that moved origin: %+v, %d facts read with git", f, ran)
	}

	gitIn(t, clone, "config", "core.hooksPath", "elsewhere")
	newProcess()
	if f, _ := statusReads(t, arm, clone); filepath.Base(f.where) != "elsewhere" {
		t.Errorf("after the config moved, hooks run from %q", f.where)
	}

	gitIn(t, clone, "merge", "-q", "--ff-only", "origin/main")
	agedBack(t, clone)
	newProcess()
	statusReads(t, arm, clone)
	files, err := os.ReadDir(folder)
	must(t, err)
	for _, f := range files {
		must(t, os.WriteFile(filepath.Join(folder, f.Name()), []byte(`{"about":"`), 0o600))
	}
	newProcess()
	if f, ran := statusReads(t, arm, clone); ran != 5 || f.name != "origin/main" {
		t.Errorf("over torn files: %+v, %d facts read with git, want 5", f, ran)
	}
}

// A clone behind its origin is read live by each process, so a tracked file
// changed since is said; and where git runs hooks from is read live where a
// config includes another file.
//
// What it costs when this fails: status says a round fast-forwards a clone
// its changed file keeps back, or that pushes run the armed hooks after an
// included file moved them, for as long as no ref moves.
func TestAFactNoGitFileShowsMovingIsNotKeptOnDisk(t *testing.T) { //nolint:paralleltest // serial: it empties the process's kept git reads
	clone, _ := refClone(t)
	keptOnDisk(t)
	home := isolate.TempDir(t)
	arm := ArmReads{Home: home}
	more := filepath.Join(home, "more")
	must(t, os.WriteFile(more, nil, 0o600))
	must(t, os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[include]\n\tpath = more\n"), 0o600))
	agedBack(t, home)

	if f, _ := statusReads(t, arm, clone); f.lag.Behind != 1 || len(f.lag.Dirty) != 0 {
		t.Fatalf("the first process: %+v", f)
	}
	must(t, os.WriteFile(filepath.Join(clone, "skein.toml"), []byte("cap = 22\n"), 0o600))
	must(t, os.WriteFile(more, []byte("[core]\n\thooksPath = elsewhere\n"), 0o600))
	newProcess()
	f, _ := statusReads(t, arm, clone)
	if len(f.lag.Dirty) != 1 {
		t.Errorf("a file changed in a clone that is behind is not said: %+v", f.lag)
	}
	if filepath.Base(f.where) != "elsewhere" {
		t.Errorf("an included file moved the hooks, and they are read from %q", f.where)
	}
}
