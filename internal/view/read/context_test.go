package read

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// homeWith is a config home whose projects folder holds dir's transcript
// session, its last reply's context ctx, after pad bytes of a hole.
func homeWith(t *testing.T, dir, session string, ctx int, pad int64) string {
	t.Helper()
	home := t.TempDir()
	folder := ProjectDir(home, dir)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	end := `{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","sessionId":"` + session + `","message":{"id":"a","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":` + strconv.Itoa(ctx) + `}}}` + "\n" +
		strings.Repeat(`{"type":"user","timestamp":"2026-10-21T12:00:01Z","message":{"role":"user","content":[{"type":"tool_result","content":"`+strings.Repeat("y", 900)+`"}]}}`+"\n", 50)
	f, err := os.Create(filepath.Join(folder, session+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("\n"+end), pad); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return home
}

// Two config homes whose projects folders resolve to one folder, as
// one whose projects is a link to the other's, list each transcript once.
//
// What it costs when this fails: every transcript is read twice, and a
// count drawn from them is doubled.
func TestTwoHomesOnOneFolderListEachTranscriptOnce(t *testing.T) {
	dir := "/acme/agents/hub"
	one := homeWith(t, dir, "s1", 5, 0)
	two := t.TempDir()
	if err := os.Symlink(filepath.Join(one, "projects"), filepath.Join(two, "projects")); err != nil {
		t.Fatal(err)
	}
	mains, _, err := transcripts(transcriptDirs([]string{one, two}, dir, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(mains) != 1 {
		t.Errorf("two homes on one folder listed %d transcripts, want 1: %v", len(mains), mains)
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
	d := t.TempDir()
	for _, p := range []string{"s1.jsonl", "s2.jsonl", "s1/subagents/a1.jsonl"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, p), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(d, "s2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if mains, subs, err := listTranscripts(d); err != nil || len(mains) != 2 || len(subs) != 1 {
		t.Fatalf("listed whole: %d, %d, %v", len(mains), len(subs), err)
	}
	locked := filepath.Join(d, "s1", "subagents")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // the test's own folder
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this user reads a folder of mode 0")
	}
	if mains, subs, err := listTranscripts(d); err == nil || len(mains) != 2 || len(subs) != 0 {
		t.Errorf("listed in part: %d, %d, %v, want the two transcripts and an error", len(mains), len(subs), err)
	}
}
