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
