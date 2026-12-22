package standin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	testkit "github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// bgLine is the line claude --bg prints for the session it started.
var bgLine = regexp.MustCompile(`(?m)^backgrounded \x{b7} ([0-9a-f]{8}) \x{b7} (\S+)$`)

// bgEntry is a background session as agents --json prints one, each key
// kept as it was printed so a missing one shows.
type bgEntry map[string]any

func listedBg(t *testing.T, argv, env []string, args ...string) []bgEntry {
	t.Helper()
	r := run(t, argv, env, append([]string{"agents", "--json"}, args...)...)
	var list []bgEntry
	if err := json.Unmarshal([]byte(r.out), &list); r.code != 0 || err != nil {
		t.Fatalf("agents --json %v: %+v, %v", args, r, err)
	}
	return list
}

// stopAtEnd stops the sessions ids name when the test ends, whatever it
// found: a session's process is the stand-in itself, and while one runs
// its folder cannot be removed. The test's context has ended by then.
func stopAtEnd(t *testing.T, argv, env []string, ids ...string) {
	t.Helper()
	t.Cleanup(func() {
		for _, id := range ids {
			c := exec.CommandContext(context.WithoutCancel(t.Context()), argv[0], append(argv[1:], "stop", id)...) //nolint:gosec // G204: the stand-in the test placed
			c.Env = append(testkit.Clean(os.Environ()), env...)
			_ = c.Run() // a session the test never started is not there to stop
		}
	})
}

// startedBg starts a background session in home through the stand-in, and
// is its short id and what the start printed; the session is stopped when
// the test ends.
func startedBg(t *testing.T, argv, env []string) (string, result) {
	t.Helper()
	r := run(t, argv, env, "--bg", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110", "--name=acme_builder-2", "--", "Pick up ticket 41.")
	m := bgLine.FindStringSubmatch(r.out)
	if r.code != 0 || m == nil || m[2] != "acme_builder-2" {
		t.Fatalf("a background start: %+v", r)
	}
	stopAtEnd(t, argv, env, m[1])
	return m[1], r
}

// The claude stand-in starts a background session as claude --bg does, in
// the shapes Claude Code 2.1.354 printed: the start names its session in
// the backgrounded line, after the service's line on a home's first start,
// and warns of the --session-id it ignores; the list holds the session
// under its short id, with a session id of claude's own choosing and a pid
// of its own, and not in the list of another folder.
//
// What it costs when this fails: the claude launcher's tests pass on
// answers the real claude never gives, and its first real start reads no id.
func TestTheClaudeStandInStartsABackgroundSessionAsClaudeDoes(t *testing.T) {
	t.Parallel()
	for _, argv := range programs(t, "claude") {
		home, elsewhere := isolate.TempDir(t), isolate.TempDir(t)
		env := []string{"CLAUDE_CONFIG_DIR=" + home, "FAKE_CLAUDE_MODE="}
		id, first := startedBg(t, argv, env)
		if !strings.HasPrefix(first.out, "Starting background service") || !strings.Contains(first.err, "ignoring --session-id") ||
			!strings.Contains(first.out, "\n  claude stop "+id+"      stop this session\n") {
			t.Errorf("the first start: %+v", first)
		}
		list := listedBg(t, argv, env)
		if len(list) != 1 {
			t.Fatalf("the list: %+v, want the one session", list)
		}
		e := list[0]
		sid, _ := e["sessionId"].(string)
		pid, _ := e["pid"].(float64)
		if e["id"] != id || !strings.HasPrefix(sid, id+"-") || sid == "0f1e2d3c-4b5a-4968-8776-655443322110" || pid <= 1 {
			t.Errorf("a running background session is listed as %+v, want it under %s with a session id and a pid of its own", e, id)
		}
		for key, want := range map[string]any{"kind": "background", "name": "acme_builder-2", "status": "idle", "state": "done"} {
			if e[key] != want {
				t.Errorf("a running background session's %s is %v, want %v", key, e[key], want)
			}
		}
		if got := listedBg(t, argv, env, "--cwd", elsewhere); len(got) != 0 {
			t.Errorf("the list of another folder holds %+v", got)
		}
	}
}

// The claude stand-in stops a background session as claude stop does: no
// error twice, and exit 1 in claude's words for an id it holds no session
// for; a stopped session is listed only under --all, with no pid and no
// status; --resume continues it under the id it had; and every call that
// is not a start, a stop or a list is still refused.
//
// What it costs when this fails: the launcher's close and resume are
// tested against a claude that forgets a stopped session, or one that
// would run claude rm for it.
func TestTheClaudeStandInStopsAndResumesAsClaudeDoes(t *testing.T) {
	t.Parallel()
	for _, argv := range programs(t, "claude") {
		env := []string{"CLAUDE_CONFIG_DIR=" + isolate.TempDir(t), "FAKE_CLAUDE_MODE="}
		id, _ := startedBg(t, argv, env)
		sid := listedBg(t, argv, env)[0]["sessionId"]
		for range 2 {
			if r := run(t, argv, env, "stop", id); r.code != 0 || r.out != "stopped "+id+"\n" {
				t.Errorf("stop: %+v", r)
			}
		}
		if got := listedBg(t, argv, env); len(got) != 0 {
			t.Errorf("a stopped session is listed without --all: %+v", got)
		}
		stopped := listedBg(t, argv, env, "--all")
		if len(stopped) != 1 || stopped[0]["id"] != id || stopped[0]["sessionId"] != sid {
			t.Fatalf("the list with --all: %+v, want the stopped session", stopped)
		}
		for _, key := range []string{"pid", "status"} {
			if v, ok := stopped[0][key]; ok {
				t.Errorf("a stopped session is listed with %s %v", key, v)
			}
		}
		if r := run(t, argv, env, "stop", "0a0a0a0a"); r.code != 1 || r.err != "No session matching '0a0a0a0a'. Run 'claude agents' to list running sessions.\n" {
			t.Errorf("a stop of no session: %+v", r)
		}
		again := run(t, argv, env, "--bg", "--resume", fmt.Sprint(sid))
		if m := bgLine.FindStringSubmatch(again.out); again.code != 0 || m == nil || m[1] != id || strings.Contains(again.out, "Starting background service") {
			t.Errorf("a resume: %+v, want session %s again and no service line", again, id)
		}
		if got := listedBg(t, argv, env); len(got) != 1 || got[0]["sessionId"] != sid {
			t.Errorf("the list after the resume: %+v", got)
		}
		for _, refused := range [][]string{{"rm", id}, {"attach", id}, {"logs", id}, {"stop"}, {"stop", id, "--force"}} {
			if r := run(t, argv, env, refused...); r.code != 64 || !strings.Contains(r.err, "the fake claude refuses") {
				t.Errorf("%v: %+v, want it refused", refused, r)
			}
		}
	}
}

// A test plants a session of its own choosing, and makes the two starts
// the launcher must survive: FAKE_CLAUDE_BG_ID names the next session's
// short id, mute starts one and prints no line that names it, and untrusted
// refuses the start in claude's words and starts nothing. A fixture's
// sessions are listed before the background ones.
//
// What it costs when this fails: the launcher's tests of a session skein
// did not start, and of a start it cannot read, test nothing.
func TestTheClaudeStandInPlantsAndMutesAndRefusesAStart(t *testing.T) {
	t.Parallel()
	for _, argv := range programs(t, "claude") {
		home := isolate.TempDir(t)
		env := []string{"CLAUDE_CONFIG_DIR=" + home, "FAKE_CLAUDE_MODE="}
		stopAtEnd(t, argv, env, "scratch", "quiet")
		untrusted := run(t, argv, append(env, "FAKE_CLAUDE_MODE=untrusted"), "--bg", "--name=hub")
		if untrusted.code != 1 || untrusted.out != "" || !strings.HasPrefix(untrusted.err, "Workspace not trusted. Run `claude` in ") {
			t.Errorf("a start in an untrusted folder: %+v", untrusted)
		}
		if got := listedBg(t, argv, env, "--all"); len(got) != 0 {
			t.Errorf("the refused start left %+v", got)
		}
		planted := run(t, argv, append(env, "FAKE_CLAUDE_BG_ID=scratch"), "--bg", "--name=notes")
		if planted.code != 0 || !strings.Contains(planted.out, "backgrounded \u00b7 scratch \u00b7 notes\n") {
			t.Errorf("a planted start: %+v", planted)
		}
		muted := run(t, argv, append(env, "FAKE_CLAUDE_MODE=mute", "FAKE_CLAUDE_BG_ID=quiet"), "--bg", "--name=hub")
		if muted.code != 0 || strings.Contains(muted.out, "backgrounded") {
			t.Errorf("a muted start: %+v", muted)
		}
		if err := os.WriteFile(filepath.Join(home, "fake-agents.json"), []byte(`[{"sessionId":"s1","pid":4242,"kind":"interactive"}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		var ids []any
		for _, e := range listedBg(t, argv, env) {
			ids = append(ids, e["id"])
		}
		if len(ids) != 3 || ids[0] != nil || ids[1] != "quiet" || ids[2] != "scratch" {
			t.Errorf("the list holds %v, want the fixture's session, then quiet and scratch", ids)
		}
	}
}
