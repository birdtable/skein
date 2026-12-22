package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/plan"
)

// Through the binary against the fake tmux: a parked builder whose last reply
// was past resume_max starts fresh, and one whose context can't be read
// resumes, never counted as 0 or as past.
//
// What it costs when this fails: a full session is resumed only to compact,
// or a conversation is dropped because its size was not read.
func TestAContextPastResumeMaxStartsFreshAndAnUnreadOneResumes(t *testing.T) {
	t.Parallel()
	unreadContextStaysUnread(t)
	_, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	wt := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
	pushed(t, wt)
	for _, args := range [][]string{{"setup", "--apply"}, {"start", "builder", "--apply"}} {
		if r := run(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	session := launchedSession(t, env, "tidy", "builder")
	tx := transcript.Path(env["CLAUDE_CONFIG_DIR"], wt, session)
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, tx, `{"sessionId":"`+session+`","type":"assistant","timestamp":"2026-06-01T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":200000,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n")
	if r := run("park", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("park: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("start", "builder"); !strings.Contains(r.Out(), "fresh: its last context, 200k tokens, is past resume_max, 180k") {
		t.Errorf("past resume_max: exit %d:\n%s", r.Code, r.Out())
	}
	writeFile(t, tx, "{}\n")
	if r := run("start", "builder"); !strings.Contains(r.Out(), "resume: its conversation") || strings.Contains(r.Out(), "resume_max") {
		t.Errorf("an unread context: exit %d:\n%s", r.Code, r.Out())
	}
}

// unreadContextStaysUnread holds the half no plan's words show, since a
// context of 0 and an unread one both resume: what the detector hands the plan
// for a context that was not read is unread, never 0.
func unreadContextStaysUnread(t *testing.T) {
	t.Helper()
	w := plan.World{Observed: map[string]plan.Observed{}}
	observe.Ends(&w, observe.Endings{
		Log:     func() (observe.EndLog, error) { return nil, os.ErrNotExist },
		Context: func(string) (int64, bool) { return 0, false },
	})
	if used, ok := w.Context("builder"); ok {
		t.Fatalf("an unread context reads %d tokens", used)
	}
}
