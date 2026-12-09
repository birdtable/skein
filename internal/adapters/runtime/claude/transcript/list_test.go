package transcript

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// writeFiles writes each path under d, with its folders, as a one-line
// transcript.
func writeFiles(t *testing.T, d string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, p), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Two config homes whose projects folders resolve to one folder, as
// one whose projects is a link to the other's, list each transcript once,
// and a folder that is not there holds none.
//
// What it costs when this fails: every transcript is read twice, and a
// count drawn from them is doubled.
func TestTwoHomesOnOneFolderListEachTranscriptOnce(t *testing.T) {
	t.Parallel()
	one, two := isolate.TempDir(t), isolate.TempDir(t)
	writeFiles(t, one, "projects/-acme-agents-hub/s1.jsonl")
	if err := os.Symlink(filepath.Join(one, "projects"), filepath.Join(two, "projects")); err != nil {
		t.Fatal(err)
	}
	dirs := []string{filepath.Join(one, "projects", "-acme-agents-hub"), filepath.Join(two, "projects", "-acme-agents-hub"), filepath.Join(two, "gone")}
	mains, subs, err := List(dirs)
	if err != nil {
		t.Fatal(err)
	}
	if len(mains) != 1 || len(subs) != 0 || mains[0].Size != 3 || mains[0].Mod.IsZero() {
		t.Errorf("two homes on one folder listed %v and %v, want the one transcript with its size and time", mains, subs)
	}
}

// A subagents folder that will not list is an error,
// with every file that did list, so the sweep is skipped and no file in
// it is retired as one Claude swept; a session with no subagents folder
// is none.
//
// What it costs when this fails: a folder that fails to list for a moment
// retires its transcripts, and the next read writes their rows again.
func TestASubagentsFolderThatWillNotListIsAnError(t *testing.T) {
	t.Parallel()
	d := isolate.TempDir(t)
	writeFiles(t, d, "s1.jsonl", "s2.jsonl", "s1/subagents/a1.jsonl", "notes.txt")
	if err := os.MkdirAll(filepath.Join(d, "s2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if mains, subs, err := List([]string{d}); err != nil || len(mains) != 2 || len(subs) != 1 {
		t.Fatalf("listed whole: %d, %d, %v", len(mains), len(subs), err)
	}
	locked := filepath.Join(d, "s1", "subagents")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this user reads a folder of mode 0") //nolint:forbidigo // tests.admission.5: root, or a system with no folder modes, reads it, so no failure to list can be made
	}
	if mains, subs, err := List([]string{d}); err == nil || len(mains) != 2 || len(subs) != 0 {
		t.Errorf("listed in part: %d, %d, %v, want the two transcripts and an error", len(mains), len(subs), err)
	}
}

// cleanupPeriodDays is read from a home's settings, and Claude's 30 holds
// where the file is missing, does not parse, or holds no count of 1 or more.
//
// What it costs when this fails: the view says history ends at 30 days on
// a machine that keeps a year, or reads a window no transcript reaches.
func TestCleanupDaysAreTheHomesSetting(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]int{
		`{"cleanupPeriodDays": 400}`: 400,
		`{"cleanupPeriodDays": 0}`:   DefaultCleanupDays,
		`{}`:                         DefaultCleanupDays,
		`not json`:                   DefaultCleanupDays,
	} {
		home := isolate.TempDir(t)
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := CleanupDays(home); got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}
	if got := CleanupDays(isolate.TempDir(t)); got != DefaultCleanupDays {
		t.Errorf("no settings: %d", got)
	}
}
