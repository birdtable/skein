package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// stateFile makes rel under the project tidy's agents folder in skein's
// state, last written ago.
func stateFile(t *testing.T, rel string, ago time.Duration) string {
	t.Helper()
	p := filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein", "tidy", "agents", rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-ago)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	return p
}

// #3475: prune's dry run names what goes and what stays, and deletes
// nothing (R1); --apply deletes a roster agent's scratch untouched for
// [disk] scratch_days and the folder of an agent no roster names, and
// keeps recent scratch and the agent's binding.
func TestPruneDeletesOnlyOnApply(t *testing.T) {
	roster, _ := grow(t, &fakeLife{})
	old := stateFile(t, "builder/scratch/old.md", 10*24*time.Hour)
	recent := stateFile(t, "builder/scratch/recent.md", time.Hour)
	bindTo(t, "tidy", "builder", session1)
	bind := filepath.Join(filepath.Dir(filepath.Dir(old)), "session.json")
	gone := filepath.Dir(stateFile(t, "gone/scratch/notes.md", time.Hour))
	dryRun(t, true)
	out, code := capture(t, func() int { return Prune(PruneOptions{File: roster}) })
	if code != 0 || !exists(old) || !exists(gone) {
		t.Fatalf("dry run: exit %d, deleted something:\n%s", code, out)
	}
	says(t, "dry run", out, "delete", "old.md", "untouched for 10 days", "no roster names gone", "keep", "recent.md", "under the 7 days", "dry run, nothing deleted", "prune --apply")
	con.SetDryRun(false)
	out, code = capture(t, func() int { return Prune(PruneOptions{File: roster}) })
	if code != 0 || exists(old) || exists(gone) || !exists(recent) || !exists(bind) {
		t.Fatalf("apply: exit %d; old %v, gone %v, recent %v, binding %v:\n%s", code, exists(old), exists(gone), exists(recent), exists(bind), out)
	}
	says(t, "apply", out, "pruned")
	if out, code := capture(t, func() int { return Prune(PruneOptions{File: roster}) }); code != 0 {
		t.Errorf("nothing left to prune: exit %d:\n%s", code, out)
	}
}

// #3475: remove prunes the removed agent's folder in skein's state as an
// orphan's, its dry run saying so and deleting nothing.
func TestRemovePrunesTheAgentsStateFolder(t *testing.T) {
	roster, _ := grow(t, &fakeLife{})
	dryRun(t, false)
	if _, code := capture(t, func() int { return Add(envDirs(t), AddOptions{File: roster, Name: "e2e", Kind: "e2e"}) }); code != 0 {
		t.Fatal("add")
	}
	notes := stateFile(t, "e2e/scratch/notes.md", time.Hour)
	con.SetDryRun(true)
	out, code := capture(t, func() int { return Remove(RemoveOptions{File: roster, Name: "e2e"}) })
	if code != 0 || !exists(notes) {
		t.Fatalf("dry run: exit %d, notes there %v:\n%s", code, exists(notes), out)
	}
	says(t, "dry run", out, "delete", "agents/e2e", "no roster names e2e")
	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Remove(RemoveOptions{File: roster, Name: "e2e"}) }); code != 0 || exists(filepath.Dir(filepath.Dir(notes))) {
		t.Errorf("apply: exit %d, the folder is there %v:\n%s", code, exists(filepath.Dir(filepath.Dir(notes))), out)
	}
}

// #3475: a clean stop prunes its agent's scratch untouched for [disk]
// scratch_days and keeps the rest; a stop whose session ended before it
// stood down prunes nothing.
func TestACleanStopPrunesItsOldScratch(t *testing.T) {
	for _, ends := range []bool{false, true} {
		p := newProject(t, oneBuilder)
		r := &retiring{Launcher: p.fake}
		swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return r, nil })
		p.worktree(t, "builder")
		p.fake.Hold("acme", "builder")
		p.session(t, map[string]string{"builder": "idle"})
		scratch := filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein", "acme", "agents", "builder", "scratch")
		old, recent := filepath.Join(scratch, "old.md"), filepath.Join(scratch, "recent.md")
		for p, ago := range map[string]time.Duration{old: 10 * 24 * time.Hour, recent: time.Hour} {
			if err := os.MkdirAll(scratch, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			at := time.Now().Add(-ago)
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
		dryRun(t, false)
		var ended <-chan struct{}
		if ends {
			ended = endOnRequest(p, "acme", "builder")
		} else {
			tellNextRequest("acme", "builder")
		}
		out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
		if ended != nil {
			<-ended
		}
		if code != 0 || exists(old) == !ends || !exists(recent) {
			t.Errorf("ended %v: exit %d, old there %v, recent there %v:\n%s", ends, code, exists(old), exists(recent), out)
		}
		if !ends && !strings.Contains(out, "untouched for 10 days") {
			t.Errorf("the stop does not say what it pruned:\n%s", out)
		}
	}
}
