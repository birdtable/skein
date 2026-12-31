package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Through the binary against the fake tmux: a parked builder whose last reply
// was past resume_max starts fresh, and one whose context can't be read
// resumes, never counted as past. That it is not counted as 0 either no
// plan's words show: internal/cli/cmd's resume_unread_test.go holds it.
//
// What it costs when this fails: a full session is resumed only to compact,
// or a conversation is dropped because its size was not read.
func TestAContextPastResumeMaxStartsFreshAndAnUnreadOneResumes(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	wt := filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1")
	pushed(t, wt)
	for _, args := range [][]string{{"fleet", "init"}, {"agent", "start", "builder-1"}} {
		if r := run(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	session := launchedSession(t, env, "tidy", "builder-1")
	tx := transcript.Path(env["CLAUDE_CONFIG_DIR"], wt, session)
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, tx, `{"sessionId":"`+session+`","type":"assistant","timestamp":"2026-06-01T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":200000,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n")
	if r := run("agent", "pause", "builder-1"); r.Code != 0 {
		t.Fatalf("park: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1", "--dry-run"); !strings.Contains(r.Out(), "fresh: its last context, 200k tokens, is past resume_max, 180k") {
		t.Errorf("past resume_max: exit %d:\n%s", r.Code, r.Out())
	}
	writeFile(t, tx, "{}\n")
	if r := run("agent", "start", "builder-1", "--dry-run"); !strings.Contains(r.Out(), "resume: its conversation") || strings.Contains(r.Out(), "resume_max") {
		t.Errorf("an unread context: exit %d:\n%s", r.Code, r.Out())
	}
}
