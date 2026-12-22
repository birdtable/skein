package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
)

// heldTwice lists session id twice in Claude's list, two live pids in a
// folder that is no agent's: one resumed by hand beside the other. They are
// this test's process and its parent, which every system has.
func (p *project) heldTwice(t *testing.T, id string) {
	t.Helper()
	p.heldBy(t, id, os.Getppid(), os.Getpid())
}

// heldBy lists session id once for each of pids.
func (p *project) heldBy(t *testing.T, id string, pids ...int) {
	t.Helper()
	var list []map[string]any
	for _, pid := range pids {
		list = append(list, map[string]any{"sessionId": id, "pid": pid, "cwd": t.TempDir(), "name": "by hand",
			"kind": "interactive", "status": "idle", "startedAt": 1792500000000})
	}
	b, _ := json.Marshal(list)
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// An agent whose pane ended is not resumed into a session another
// live process holds. The plan queues it and names the pids, nothing starts,
// status names the second process, apart from the agent's own, and leaves its state as
// it was, and a dry run writes nothing. With the list unreadable the
// start is refused too: the check fails closed.
//
// What it costs when this fails: skein resumes a conversation a person has
// resumed by hand, and both append to one transcript.
func TestAResumeIntoASessionAnotherProcessHoldsIsRefused(t *testing.T) {
	p := newProject(t, parkRoster)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "builder", SessionID: id, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	p.fake.Exit("acme", "builder", 137)
	p.heldTwice(t, id)
	before := len(lines(t))

	dryRun(t, true)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if !strings.Contains(out, "session "+id[:8]+" is already held by pid ") || !strings.Contains(out, "pid "+strconv.Itoa(os.Getppid())+" (started") || !strings.Contains(out, "pid "+strconv.Itoa(os.Getpid())+" (started") || !strings.Contains(out, "resumed by hand") || len(p.starts()) != 1 || p.closes() != 0 || len(lines(t)) != before {
		t.Fatalf("dry up: exit %d starts %v closes %d\n%s", code, p.starts(), p.closes(), out)
	}
	dryRun(t, false)
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if len(p.starts()) != 1 || p.closes() != 0 || strings.Contains(out, "queued 1st") || !strings.Contains(out, "held         builder") || !strings.Contains(out, "already held by pid") {
		t.Fatalf("up --apply: exit %d starts %v closes %d\n%s", code, p.starts(), p.closes(), out)
	}

	rep, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if len(rep.Agents) != 1 || !strings.Contains(rep.Agents[0].Note, "its session is also held by pid "+strconv.Itoa(os.Getpid())+", since 12:40Z, a process skein did not bind to it") {
		t.Errorf("status: exit %d %+v", code, rep.Agents)
	}

	// The holder is gone: the same plan resumes it.
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(p.starts()) != 2 || !strings.Contains(out, "resume: its conversation") {
		t.Fatalf("up after the holder ended: exit %d starts %v\n%s", code, p.starts(), out)
	}
}

// The incident's own case. The agent's pane is gone, its binding
// names no pid, and one claude --resume run by hand holds the session. That
// lone holder is not the agent's: nothing of the agent runs, so the resume is
// queued, not started beside it.
//
// What it costs when this fails: a lone hand-run holder reads as the agent's
// own process, and the start passes into a session it holds.
func TestAResumeIntoASessionOneUnboundProcessHoldsIsQueued(t *testing.T) {
	p := newProject(t, parkRoster)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "builder", SessionID: id, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	p.fake.Exit("acme", "builder", 137)
	p.heldBy(t, id, os.Getpid())

	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if len(p.starts()) != 1 || strings.Contains(out, "queued 1st") || !strings.Contains(out, "held         builder") || !strings.Contains(out, "already held by pid "+strconv.Itoa(os.Getpid())) {
		t.Fatalf("up --apply: exit %d starts %v\n%s", code, p.starts(), out)
	}
}
