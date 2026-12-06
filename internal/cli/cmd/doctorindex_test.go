package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// doctor says how far the index is behind the machine's
// transcripts, and --rebuild-index empties it and reads every transcript
// and the ledger into it again, only with --apply (R1).
//
// What it costs when this fails: an index that fell behind, or holds
// what it should not, can only be fixed by deleting a folder by hand.
func TestDoctorSaysTheIndexsLagAndRebuildsItWithApply(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	dir := filepath.Join(home, "projects", "-acme-agents-hub")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","timestamp":"2026-10-21T12:00:00Z","sessionId":"s1","message":{"role":"user","content":"go"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // the ledger is the test's, never the machine's
	lg := filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein", ledger.FileName)
	if err := os.MkdirAll(filepath.Dir(lg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lg, []byte(`{"schema":1,"at":"2026-10-21T12:00:00Z","project":"acme","agent":"hub","action":"started","session":"s1"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	swap(t, &openIndex, func(paths.Dirs) (*index.Index, error) {
		return index.Open(t.Context(), state, index.Options{Format: transcript.CheckpointVersion})
	})

	d := readIndex(t.Context(), paths.Dirs{}, mustHomes(t))
	if d.Unread != "" || d.Files != 0 || d.Unindexed != 1 || d.UnindexedBytes != int64(len(line)) || d.Behind != 0 {
		t.Fatalf("before a read: %+v", d)
	}
	dryRun(t, true)
	out, code := capture(t, RebuildIndex)
	if code != 0 || !strings.Contains(out, "read 1 transcript, the ledger, the run logs and the hook events into it again") || !strings.Contains(out, "--rebuild-index --apply") {
		t.Errorf("the dry run: exit %d:\n%s", code, out)
	}
	if d := readIndex(t.Context(), paths.Dirs{}, mustHomes(t)); d.Files != 0 {
		t.Errorf("a dry run wrote the index: %+v", d)
	}
	dryRun(t, false)
	out, code = capture(t, RebuildIndex)
	if code != 0 || !strings.Contains(out, "rebuilt the index: 1 transcript,") || !strings.Contains(out, "; the ledger read; the run logs read from 0 places; the hook events of 0 projects read") {
		t.Errorf("the rebuild: exit %d:\n%s", code, out)
	}
	if d := readIndex(t.Context(), paths.Dirs{}, mustHomes(t)); d.Files != 1 || d.Unindexed != 0 || d.Behind != 0 || d.LastRead == nil {
		t.Errorf("after the rebuild: %+v", d)
	}
}

// A machine with no transcript, no ledger, no run log and no hook
// event rebuilds its index with --apply and says it read none: an empty
// rebuild commits no round, and that is no failure.
//
// What it costs when this fails: doctor --rebuild-index --apply ends failed on
// a new machine, "the index did not take the rebuild", and a person goes
// looking for a lock or a broken file that is not there.
func TestAnEmptyRebuildIsARebuild(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	state := t.TempDir()
	swap(t, &openIndex, func(paths.Dirs) (*index.Index, error) {
		return index.Open(t.Context(), state, index.Options{Format: transcript.CheckpointVersion})
	})
	dryRun(t, false)
	out, code := capture(t, RebuildIndex)
	if code != 0 || !strings.Contains(out, "rebuilt the index: 0 transcripts,") || strings.Contains(out, "did not take the rebuild") {
		t.Errorf("an empty rebuild: exit %d:\n%s", code, out)
	}
}

func mustHomes(t *testing.T) []claude.Home {
	t.Helper()
	_, homes, _, err := machineHomes(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	return homes
}

// doctor names this skein's index, and each index another
// skein keeps beside it, with its version, size and last write, and which
// is due for removal, unwritten past the keep: never a copy set aside,
// never this one's own.
//
// What it costs when this fails: one index per version builds up on the
// operator's disk unseen, or a release and a build on one machine look
// like they share a file they do not.
func TestDoctorNamesTheIndexesOtherSkeinsKeep(t *testing.T) {
	folders := paths.Dirs{State: t.TempDir()} // handed down, as doctor's start reads them (#3455)
	dir, err := index.Dir(folders)
	if err != nil {
		t.Fatal(err)
	}
	x, err := index.Open(t.Context(), dir, index.Options{})
	if err != nil {
		t.Fatal(err)
	}
	x.Close()
	b, err := os.ReadFile(filepath.Join(dir, index.File))
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{index.Shared: b, "index-9.9.db": []byte("not a database"), "index-old-2026-10-21T130000.db": b} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().AddDate(0, 0, -index.DefaultKeepDays-1)
	if err := os.Chtimes(filepath.Join(dir, "index-9.9.db"), long, long); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	swap(t, &openIndex, func(paths.Dirs) (*index.Index, error) {
		return index.Open(t.Context(), state, index.Options{Format: transcript.CheckpointVersion})
	})
	d := readIndex(t.Context(), folders, nil)
	if d.File != index.File || len(d.Others) != 2 || d.Others[0].Name != "index-9.9.db" || d.Others[0].Version != "" || !d.Others[0].Due || d.Others[1].Due ||
		d.Others[1].Name != index.Shared || d.Others[1].Version != fmt.Sprintf("%d.%d", index.Major, index.Minor) || d.Others[1].Bytes < int64(len(b)) {
		t.Fatalf("%+v", d)
	}
	out, _ := capture(t, func() int { printIndex(d); return 0 })
	for _, want := range []string{"index.db, version " + d.Others[1].Version + ", ", "index-9.9.db, of a version not read, 14 B, last written ", fmt.Sprintf(": unwritten past %d days: the next upkeep removes it", index.DefaultKeepDays), ": another skein's, kept for it"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor does not say %q:\n%s", want, out)
		}
	}
}
