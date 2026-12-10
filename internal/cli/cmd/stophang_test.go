package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/standdown"
)

const (
	recordedA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	liveB     = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// soloBuilder is a project of one agent, builder, held by the fake launcher
// in a clean, pushed worktree.
func soloBuilder(t *testing.T) (*project, string) {
	t.Helper()
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	dir := p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	dryRun(t, false)
	return p, dir
}

// listed is the runtime's list holding each of sessions in dir, by id, with
// its pid and status.
func listed(t *testing.T, p *project, dir string, sessions ...[3]string) {
	t.Helper()
	var list []map[string]any
	for _, s := range sessions {
		pid := 1
		if s[1] != "1" {
			pid = 99999
		}
		list = append(list, map[string]any{"sessionId": s[0], "pid": pid, "cwd": dir, "name": "builder", "kind": "interactive", "status": s[2], "startedAt": 1792500000000})
	}
	b, _ := json.Marshal(list)
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// recordOf is the runtime's record of session sid in pid, started at
// start, in dir: what fills the list's procStart.
func recordOf(t *testing.T, p *project, dir, sid string, pid int, start string) {
	t.Helper()
	d := filepath.Join(p.claude, "sessions")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"pid":%d,"cwd":%q,"sessionId":%q,"status":"idle","procStart":%q,"statusUpdatedAt":%d}`, pid, dir, sid, start, time.Now().UnixMilli())
	if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("%d.json", pid)), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Seen live: an agent's record names session A,
// and its process, resumed by hand, runs session B. status names the two;
// a stop asks B, not A, says so, and moves the record to B, so the next
// start resumes it; once B has read the request and is idle, the stop
// closes it. It never waits on A, whose process is gone.
//
// What it costs when this fails: the stop waits on a session that will
// never answer, the agent shows working, and the stop is ended by hand.
func TestAStopAsksTheSessionThatRunsNotTheOneRecorded(t *testing.T) {
	p, dir := soloBuilder(t)
	swap(t, &proc.StartOf, func(pid int) (string, error) {
		if pid == 1 {
			return "a", nil
		}
		return "", proc.ErrGone
	})
	one := 1
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "builder", SessionID: recordedA, PID: &one, PIDStart: "a", Cwd: dir, Source: "startup", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	listed(t, p, dir, [3]string{recordedA, "99999", "busy"}, [3]string{liveB, "1", "idle"})
	recordOf(t, p, dir, liveB, 1, "a") // the runtime's record of B: its process, and when that started

	r, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 || len(r.Agents) != 1 || !strings.Contains(r.Agents[0].Note, "builder runs session bbbbbbbb (pid 1), not the recorded aaaaaaaa: it was resumed outside skein") {
		t.Fatalf("status: exit %d %+v", code, r.Agents)
	}

	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: 50 * time.Millisecond}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "builder runs session bbbbbbbb (pid 1), not the recorded aaaaaaaa: it was resumed outside skein: the stand-down asks bbbbbbbb") ||
		!strings.Contains(out, "session bbbbbbbb (pid 1)") || !strings.Contains(out, "not delivered") {
		t.Fatalf("a stop before B read it: exit %d\n%s", code, out)
	}
	req, err := standdown.Read(envDirs(t), "acme", "builder")
	if err != nil || req.Session != liveB {
		t.Fatalf("the request: %+v %v, want session %s", req, err, liveB)
	}
	if b, err := bound.Read(t.Context(), envDirs(t), "acme", "builder"); err != nil || b.SessionID != recordedA {
		t.Errorf("the record after a stop that was not accepted: %+v %v, want it left at %s", b, err, recordedA)
	}

	// B's own hook reads the request (its FileChanged), and B is idle
	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_AGENT", "builder")
	path, _ := standdown.Path(envDirs(t), "acme", "builder")
	swap[io.Reader](t, &hookIn, strings.NewReader(`{"session_id": "`+liveB+`", "file_path": "`+path+`"}`))
	var errb strings.Builder
	swap[io.Writer](t, &hookErr, &errb)
	if code := Hook("", "claude", "FileChanged", ""); code != 2 || !strings.Contains(errb.String(), "stand down now") {
		t.Fatalf("B's wake: %d %q", code, errb.String())
	}
	t.Setenv("SKEIN_AGENT", "")
	t.Setenv("SKEIN_PROJECT", "")
	out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	if code != 0 || !strings.Contains(out, "builder stood down clean, pushed, and is closed") || p.closes() != 1 {
		t.Fatalf("the stop once B stood down: exit %d, %d closes\n%s", code, p.closes(), out)
	}
	if b, err := bound.Read(t.Context(), envDirs(t), "acme", "builder"); err != nil || b.SessionID != liveB || b.Source != SourceObserved || b.PIDStart != "a" || b.PID == nil || *b.PID != 1 {
		t.Errorf("the record after the accepted stop: %+v %v, want %s in pid 1 started a", b, err, liveB)
	}
}

// An idle agent whose hook never reads the stand-down (it loads no
// skein hook, or its wake does not fire) is not waited on for the whole of
// a long stop: once deliverWait passes with the request unread, the stop
// ends, non-zero, naming the session and process it asked, that no hook
// read it, and what the worktree holds that is not saved. Nothing is
// closed.
//
// What it costs when this fails: stop hangs on an idle agent for its whole
// wait, or for good, and a person ends the session by hand with its work
// unsaved.
func TestAStopOnAnAgentThatNeverReadsItEndsWithinItsBoundNamingWhatItAsked(t *testing.T) {
	p, dir := soloBuilder(t)
	swap(t, &proc.StartOf, func(int) (string, error) { return "a", nil })
	p.session(t, map[string]string{"builder": "idle"})
	_ = os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o600)
	swap(t, &deliverWait, 100*time.Millisecond)
	start := time.Now()
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: time.Hour}) })
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the stop took %s, past its bound", took)
	}
	for _, want := range []string{
		"builder has not settled in 100ms: session 11111111 (pid 1) is idle",
		"not delivered: no hook of that session has read it",
		"its worktree holds what is not saved: 1 changed path not committed",
	} {
		if code != ending.Code(ending.Refused) || !strings.Contains(out, want) {
			t.Errorf("exit %d, no %q in:\n%s", code, want, out)
		}
	}
	if p.closes() != 0 {
		t.Error("a stop that was not heard closed the session")
	}
	r, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 || len(r.Agents) != 1 || !strings.Contains(r.Agents[0].Note, "asked to stand down at ") || !strings.Contains(r.Agents[0].Note, ", not delivered yet: no hook of its session has read it") {
		t.Errorf("status of the agent asked and not told: exit %d %+v", code, r.Agents)
	}
}

const personsP = "99aa99aa-0000-4000-8000-000000000000"

// #668's proof, the harmful direction: an agent's record is gone, and a
// person's session runs in its folder in another process. Nothing ties
// that session to the agent but the folder, so the stop names it and never
// asks it: the request names the recorded session, the person's session
// is not told when its hook reads, and nothing is closed through it.
//
// What it costs when this fails: skein tells a person's session to stand
// down, and closes the agent's pane on the person's word.
func TestAStopNeverAsksASessionTiedToTheAgentByItsFolderAlone(t *testing.T) {
	p, dir := soloBuilder(t)
	swap(t, &proc.StartOf, func(int) (string, error) { return "b", nil })
	one := 1
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "builder", SessionID: recordedA, PID: &one, PIDStart: "a", Cwd: dir, Source: "startup", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	listed(t, p, dir, [3]string{personsP, "99999", "idle"})
	recordOf(t, p, dir, personsP, 99999, "b")
	swap(t, &deliverWait, 100*time.Millisecond)

	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: time.Hour}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "a session runs in builder's folder that skein did not start: 99aa99aa (pid 99999); it is not asked") ||
		!strings.Contains(out, "session aaaaaaaa (its process is not read) is not running in any process the runtime's list holds") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	req, err := standdown.Read(envDirs(t), "acme", "builder")
	if err != nil || req.Session != recordedA {
		t.Fatalf("the request: %+v %v, want the recorded %s", req, err, recordedA)
	}
	if d, _ := standdown.Deliver(envDirs(t), "acme", "builder", personsP, false); d == standdown.Tell {
		t.Error("the person's session was told to stand down")
	}
	if p.closes() != 0 {
		t.Errorf("the agent's pane was closed on a person's session: %d closes", p.closes())
	}
	if b, _ := bound.Read(t.Context(), envDirs(t), "acme", "builder"); b.SessionID != recordedA {
		t.Errorf("the record moved to the person's session: %+v", b)
	}
}

// #668's proof: status's pane reading writes the agent's note again, and
// the note naming a session resumed outside skein stays on it.
//
// What it costs when this fails: status says "waiting on you" with the
// recorded session, and nothing of the session that runs.
func TestTheResumedNoteOutlivesThePanesReading(t *testing.T) {
	t.Parallel()
	a := AgentStatus{Name: "builder", Note: "runs session bbbbbbbb", resumed: "builder runs session bbbbbbbb (pid 1), not the recorded aaaaaaaa: it was resumed outside skein"}
	markPane(&a, spec.Holding{Is: spec.HoldHeld}, nil)
	if a.State != string(contract.WaitingOnYou) || !strings.Contains(a.Note, a.resumed) {
		t.Errorf("after the pane's reading: %+v", a)
	}
}
