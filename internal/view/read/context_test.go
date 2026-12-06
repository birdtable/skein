package read

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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

// An agent's context is read from its transcript's end back to its
// last reply, so a 700 MB transcript costs at most 1 MB of reading, where
// status parsed it all on every run.
//
// What it costs when this fails: status on a fleet whose lead has run for
// weeks takes six seconds, and as long again the next time.
func TestContextNowReadsAMegabyteOfA700MBTranscript(t *testing.T) {
	dir := "/acme/agents/hub"
	home := homeWith(t, dir, "s1", 120403, 700<<20)
	used, read := contextNow([]string{home}, dir, nil, "s1", nil, time.Now())
	if used == nil || *used != 120403 {
		t.Fatalf("context %v, want 120403", used)
	}
	if read > 1<<20 {
		t.Errorf("read %d bytes of a 700 MB transcript, want at most 1 MB", read)
	}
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

// Agents that share a dir share its transcripts folder. An agent with
// no session of its own reads no context from the other's transcript, and an
// agent with one reads its own even when the other's is newer.
//
// What it costs when this fails: status shows a not-started agent another
// session's figure, over its limit, and a park or a wake follows from it.
func TestAgentsSharingADirReadTheirOwnContext(t *testing.T) {
	dir := "/acme/agents/shared"
	home := homeWith(t, dir, "orchestrator-s", 362331, 0)
	other := homeWith(t, dir, "reviewer-s", 1200, 0)
	folder := ProjectDir(home, dir)
	b, err := os.ReadFile(filepath.Join(ProjectDir(other, dir), "reviewer-s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "reviewer-s.jsonl"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(filepath.Join(folder, "reviewer-s.jsonl"), now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	homes := []string{home}
	both := map[string]bool{"orchestrator-s": true, "reviewer-s": true}
	if got, _ := contextNow(homes, dir, nil, "", map[string]bool{"orchestrator-s": true, "reviewer-s": true}, now); got != nil {
		t.Errorf("an agent that never ran reads %d from another's session", *got)
	}
	if got, _ := contextNow(homes, dir, nil, "orchestrator-s", both, now); got == nil || *got != 362331 {
		t.Errorf("the orchestrator reads %v, want its own 362331 though the reviewer's is newer", got)
	}
	if got, _ := contextNow(homes, dir, nil, "", nil, now); got == nil {
		t.Error("with no other agent the newest transcript is still read")
	}
}
