package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/ask"
)

// stateFile makes rel under the project tidy's agents folder in skein's
// state, last written ago.
func stateFile(t *testing.T, rel string, ago time.Duration) string {
	t.Helper()
	p := filepath.Join(envDirs(t).State, "tidy", "agents", rel)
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

// prune's dry run, at a terminal, names what goes, how much, and what
// stays, and deletes nothing (R1); without it prune deletes a roster agent's
// scratch untouched for [disk] scratch_days and the folder of an agent no
// roster names, and keeps recent scratch.
func TestPruneDeletesNothingInADryRun(t *testing.T) { //nolint:paralleltest // serial: it sets con.DryRun()
	roster, _ := grow(t, &fakeLife{})
	old := stateFile(t, "builder/scratch/old.md", 10*24*time.Hour)
	recent := stateFile(t, "builder/scratch/recent.md", time.Hour)
	bindTo(t, "tidy", "builder", session1)
	gone := filepath.Dir(stateFile(t, "gone/scratch/notes.md", time.Hour))
	was, p := con, &ask.Person{}
	atTerminal(t, p)
	dryRun(t, true)
	code := Prune(PruneOptions{File: roster})
	out := p.Said()
	if code != 0 || !exists(old) || !exists(gone) {
		t.Fatalf("dry run: exit %d, deleted something:\n%s", code, out)
	}
	says(t, "dry run", out, "delete", "old.md", "untouched for 10 days", "no roster names gone", "keep", "recent.md", "under the 7 days", "would be freed", "dry run, nothing deleted")
	useConsole(t, was)
	dryRun(t, false)
	out, code = capture(t, func() int { return Prune(PruneOptions{File: roster}) })
	if code != 0 || exists(old) || exists(gone) || !exists(recent) {
		t.Fatalf("apply: exit %d; old %v, gone %v, recent %v:\n%s", code, exists(old), exists(gone), exists(recent), out)
	}
	says(t, "apply", out, "pruned")
	if out, code := capture(t, func() int { return Prune(PruneOptions{File: roster}) }); code != 0 {
		t.Errorf("nothing left to prune: exit %d:\n%s", code, out)
	}
}

// With no terminal and no yes, prune is a usage error naming --yes, and so
// is a yes nobody is there to give; --dry-run says the plan and exits 0; an
// agent's is refused, with a yes or not. None of them deletes.
//
// What it costs when this fails: a script or an agent deletes the notes of
// every agent of the fleet with nobody asked.
func TestPruneDeletesNothingNobodySaidYesTo(t *testing.T) { //nolint:paralleltest // serial: it sets SKEIN_AGENT and con.DryRun()
	roster, _ := grow(t, &fakeLife{})
	gone := filepath.Dir(stateFile(t, "gone/scratch/notes.md", time.Hour))
	for _, c := range []struct {
		name, agent string
		asks, yes   bool
		code        int
		says        string
	}{
		{name: "no terminal", asks: true, code: ending.Code(ending.Usage), says: "skein prune --yes"},
		{name: "--dry-run", says: "would be freed"},
		{name: "an agent", agent: "builder", asks: true, code: ending.Code(ending.Refused), says: "builder is an agent"},
		{name: "an agent's --yes", agent: "builder", asks: true, yes: true, code: ending.Code(ending.Refused), says: "builder is an agent"},
	} {
		t.Setenv("SKEIN_AGENT", c.agent)
		dryRun(t, true)
		swap(t, &Typed, "skein prune")
		prune := func() int { return Prune(PruneOptions{File: roster}) }
		out, code := capture(t, func() int {
			if c.asks {
				return AskFirst(Question{Ask: "delete what is listed", Noun: "a prune"}, c.yes, prune)
			}
			return prune()
		})
		if code != c.code || !exists(gone) {
			t.Errorf("%s: exit %d, want %d; the folder is there %v:\n%s", c.name, code, c.code, exists(gone), out)
		}
		says(t, c.name, out, c.says)
	}
}

// remove prunes the removed agent's folder in skein's state as an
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
	says(t, "dry run", out, "delete", filepath.Join("agents", "e2e"), "no roster names e2e")
	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Remove(RemoveOptions{File: roster, Name: "e2e"}) }); code != 0 || exists(filepath.Dir(filepath.Dir(notes))) {
		t.Errorf("apply: exit %d, the folder is there %v:\n%s", code, exists(filepath.Dir(filepath.Dir(notes))), out)
	}
}

// a clean stop prunes its agent's scratch untouched for [disk]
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
		scratch := filepath.Join(envDirs(t).State, "acme", "agents", "builder", "scratch")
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
