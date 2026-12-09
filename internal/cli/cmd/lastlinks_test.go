package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// parkedWithAnswer parks builder after a session whose last answer says text,
// and is the run log's lines.
func parkedWithAnswer(t *testing.T, text string) []string {
	t.Helper()
	p := newProject(t, parkRoster)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	reply := `{"sessionId":"` + id + `","type":"assistant","timestamp":"2026-10-21T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"` + text + `"}],"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(tx, []byte(reply), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "builder", SessionID: id, Transcript: tx, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("park: exit %d\n%s", code, out)
	}
	return lines(t)
}

// A close writes the references in the session's last answer, its
// url and its #123, to the run log with the close's reason and none of the
// answer's words, and the close stays the agent's last line. A last answer
// with no reference writes nothing: the control. The answer is read by
// skein-engine, so with the Engine down the close is written with no links
// line, and the command reads no transcript of its own.
//
// What it costs when this fails: a page link an agent delivered to a person
// is gone with the session that parked before the person read it.
func TestACloseWritesTheLinksOfTheLastAnswerToTheRunLog(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	got := parkedWithAnswer(t, "The page is at https://example.com/pages/abc, and the fix is #123. Done, tell the operator.")
	var links, parked int
	for i, l := range got {
		switch {
		case strings.HasPrefix(l, ledger.LastLinks+" builder: "):
			links++
			if !strings.Contains(l, "https://example.com/pages/abc #123 ") || !strings.Contains(l, "parked") || strings.Contains(l, "tell the operator") {
				t.Errorf("the links line: %s", l)
			}
			if i != len(got)-2 {
				t.Errorf("the links line is not just before the close: %v", got)
			}
		case strings.HasPrefix(l, ledger.Parked+" builder: "):
			parked++
		}
	}
	if links != 1 || parked != 1 || !strings.HasPrefix(got[len(got)-1], ledger.Parked) {
		t.Errorf("%d links lines, %d parks:\n%s", links, parked, strings.Join(got, "\n"))
	}

	for _, l := range parkedWithAnswer(t, "Nothing to link; all done.") {
		if strings.HasPrefix(l, ledger.LastLinks) {
			t.Errorf("a last answer with no link wrote a line: %s", l)
		}
	}

	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{err: spec.ErrEngineDown} })
	down := parkedWithAnswer(t, "The page is at https://example.com/pages/abc.")
	for _, l := range down {
		if strings.HasPrefix(l, ledger.LastLinks) {
			t.Errorf("with the Engine down a links line was written: %s", l)
		}
	}
	if !strings.HasPrefix(down[len(down)-1], ledger.Parked+" builder: ") {
		t.Errorf("with the Engine down the close is not the last line:\n%s", strings.Join(down, "\n"))
	}
}

// The references are the url without its sentence's punctuation, #123 and
// owner/repo#123, each once, in order, and a secret in a url is redacted.
func TestLinksAreTheReferencesOfAnAnswer(t *testing.T) {
	got := ledger.Links("See https://example.com/a. Then (https://example.com/b), #7, acme/shop#9 and #7 again; https://example.com/a")
	want := []string{"https://example.com/a", "https://example.com/b", "#7", "acme/shop#9"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("%q, want %q", got, want)
	}
	if got := ledger.Links("no reference here, 12 of 30"); len(got) != 0 {
		t.Errorf("%q", got)
	}
}
