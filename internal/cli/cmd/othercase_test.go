package cmd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// inOtherCase has Claude's list name one session a person started by hand,
// under no agent's name, in agent's folder with its last name in capitals.
// The spelling is text in the list alone: no such folder is made, so the test
// reads the same on a file system that keeps case apart. It answers the
// spelling.
func (p *project) inOtherCase(t *testing.T, agent string) string {
	t.Helper()
	cwd := filepath.Join(p.home, "agents", strings.ToUpper(agent))
	list := `[{"sessionId":"11111111-1111-4111-8111-111111111111","pid":` + strconv.Itoa(os.Getpid()) + `,"cwd":` + js(cwd) +
		`,"name":"by-hand","kind":"interactive","status":"busy","startedAt":1792500000000}]`
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	return cwd
}

// keptFor is the reason a folder stays for the session inOtherCase lists.
func keptFor() string {
	return "session by-hand (pid " + strconv.Itoa(os.Getpid()) + ") runs in "
}

// oldFile writes path, last changed ten days ago.
func oldFile(t *testing.T, path string) string {
	t.Helper()
	putFile(t, path, "x", 0o600)
	at := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	return path
}

// remove refuses while a session works in the agent's folder written in
// another letter case, over a real worktree that git reads as clean and
// pushed: its ignored files are there after, the roster is as it was, and the
// session is not asked to stand down.
//
// What it costs when this fails: remove deletes the worktree under a session
// that runs, with every file git ignores in it.
func TestRemoveKeepsAWorktreeASessionWorksInUnderAnotherCase(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, strings.Replace(oneBuilder, "[agents]\n", "[agents]\nother = { kind = \"builder\", repo = \"me/acme\" }\n", 1))
	swap(t, &folderReads, lifecycle.Reads(clones{}))
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
	origin, main := filepath.Join(isolate.TempDir(t), "o.git"), filepath.Join(p.home, "repos", "me", "acme")
	dir := filepath.Join(p.home, "agents", "builder")
	git(t, "", "init", "-q", "--bare", "-b", "main", origin)
	git(t, "", "init", "-q", "-b", "main", main)
	git(t, main, "config", "user.name", "t")
	git(t, main, "config", "user.email", "t@example.com")
	putFile(t, filepath.Join(main, ".gitignore"), "*.local\n", 0o600)
	git(t, main, "add", ".gitignore")
	git(t, main, "commit", "-q", "-m", "one")
	git(t, main, "remote", "add", "origin", origin)
	git(t, main, "worktree", "add", "-q", "-b", "builder", dir)
	git(t, dir, "push", "-q", "-u", "origin", "builder")
	ignored := filepath.Join(dir, "notes.local")
	putFile(t, ignored, "x", 0o600)
	cwd := p.inOtherCase(t, "builder")
	before, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}

	dryRun(t, false)
	out, code := capture(t, func() int { return Remove(RemoveOptions{File: p.file, Name: "builder"}) })
	if !exists(ignored) {
		t.Errorf("the ignored file is gone")
	}
	if after, err := os.ReadFile(p.file); err != nil || string(after) != string(before) {
		t.Errorf("the roster changed: %v\n%s", err, after)
	}
	if code != ending.Code(ending.Refused) || strings.Contains(out, "stand-down") {
		t.Errorf("exit %d", code)
	}
	says(t, "remove", out, "refused", "builder stays in the roster", keptFor()+cwd, "builder's folder but for letter case")
}

// prune keeps an agent's old scratch, and the whole state folder of an agent
// no roster names, while a session works in the agent's folder written in
// another letter case, and says which session; the Engine's round, which
// deletes with no person there, keeps the same.
//
// What it costs when this fails: a session that runs loses the files it keeps
// outside its worktree, by hand or in the night by the Engine.
func TestPruneKeepsTheFilesOfASessionUnderAnotherCase(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	for _, agent := range []string{"builder", "gone"} { //nolint:paralleltest // serial: newProject sets the environment; one in the roster, one in none
		for _, by := range []string{"by hand", "the round"} {
			t.Run(agent+", "+by, func(t *testing.T) {
				p := newProject(t, oneBuilder)
				cwd := p.inOtherCase(t, agent)
				old := oldFile(t, filepath.Join(envDirs(t).State, "acme", "agents", agent, "scratch", "old.md"))
				dryRun(t, false)
				if by == "by hand" {
					out, code := capture(t, func() int { return Prune(PruneOptions{File: p.file}) })
					if code != 0 {
						t.Errorf("exit %d", code)
					}
					says(t, "prune", out, "keep", keptFor()+cwd, agent+"'s folder but for letter case")
				} else {
					fl, code := openFleet(envDirs(t), p.file)
					if code != 0 {
						t.Fatalf("the fleet did not open: exit %d", code)
					}
					bg := beside.New(t.Context(), fl.Dirs, "acme", time.Now, t.Logf)
					out, _ := capture(t, func() int { pruneRound(t.Context(), fl, nil, bg); bg.Wait(); return 0 })
					says(t, "the round", out, "the Engine's prune runs beside the round")
				}
				if !exists(old) {
					t.Error("the session's file is gone")
				}
			})
		}
	}
}

// The guard is a refusal and never "it runs", for a session that is live or
// whose life is unread; one that has ended keeps nothing; and the agent's own
// session, bound to it, is its own whatever case its record writes.
//
// What it costs when this fails: remove stands down a session that is not the
// agent's, a dead record keeps a folder for good, or an agent's own session
// can no longer be stopped.
func TestASessionUnderAnotherCaseIsARefusalAndNeverTheAgents(t *testing.T) { //nolint:paralleltest // serial: it swaps liveness
	dir := filepath.Join(isolate.TempDir(t), "agents", "builder")
	reads := []spec.SessionRead{{Record: spec.Session{SessionID: "s-1", PID: 7, ProcStart: "then", Cwd: filepath.Join(filepath.Dir(dir), "BUILDER")}}}
	for _, c := range []struct {
		name    string
		life    spec.Tri
		binding *state.Binding
		runs    bool
		why     string
	}{
		{"it runs", spec.Yes, nil, false, "session s-1 (pid 7) runs in "},
		{"its life is unread", spec.Unread, nil, false, "session s-1 (pid 7) may run in "},
		{"it has ended", spec.No, nil, false, ""},
		{"it is the agent's own, by its binding", spec.Yes, &state.Binding{SessionID: "s-1"}, true, ""},
	} {
		swap(t, &liveness, func(int, string) spec.Tri { return c.life })
		cands := []contract.Candidate{{Agent: "builder", Dir: dir, Binding: c.binding}}
		s := running("builder", cands, nil, reads, nil)
		why := otherCase("builder", cands, reads)
		if s.Running != c.runs || s.Unread != "" || (why == "") != (c.why == "") || !strings.HasPrefix(why, c.why) {
			t.Errorf("%s: runs %v, unread %q, kept for %q; want runs %v, kept for %q", c.name, s.Running, s.Unread, why, c.runs, c.why)
		}
	}
}

// A launcher that holds a workspace by skein's reading is told it could not
// be read, which holds it, for such a session.
//
// What it costs when this fails: a workspace is archived, and a session
// workspace's scratch deleted, under a session that runs.
func TestALaunchersHoldKeepsASessionUnderAnotherCase(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, oneBuilder)
	cwd := p.inOtherCase(t, "builder")
	f, err := formation.Load(envDirs(t), p.file)
	if err != nil {
		t.Fatal(err)
	}
	runs, why := statusRead{dirs: envDirs(t)}.sessionAlive(f)(t.Context(), "builder", filepath.Join(p.home, "agents", "builder"))
	if runs || !strings.Contains(why, keptFor()+cwd) {
		t.Errorf("runs %v, why %q", runs, why)
	}
}

// start and status answer for such a session as they did: it is no agent's,
// so builder is not started, and a start starts it.
//
// What it costs when this fails: the guard on a delete has changed what
// starts, which is the full match's to change.
func TestStartAndStatusTakeASessionUnderAnotherCaseForNoAgents(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, oneBuilder)
	p.worktree(t, "builder")
	p.inOtherCase(t, "builder")
	r, code := ReadStatus(t.Context(), envDirs(t), p.file)
	if code != 0 || len(r.Agents) != 1 || r.Agents[0].State != string(contract.NotStarted) {
		t.Errorf("status: exit %d, %+v", code, r.Agents)
	}
	dryRun(t, false)
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if s := p.starts(); code != 0 || len(s) != 1 {
		t.Errorf("start: exit %d, started %v\n%s", code, s, out)
	}
}
