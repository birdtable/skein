package plan

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// A worktree step runs before the start it is for and
// is logged with the plan's words; a step that fails is logged, and its
// start does not run, while the next agent's goes on; a blocked start runs
// nothing and is logged once, as a refusal is.
//
// What it costs when this fails: an agent starts in a folder that was never
// made, or a folder is made with nothing in the log to say why.
func TestAWorktreeStepRunsBeforeItsStartAndAFailedOneHoldsIt(t *testing.T) {
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	agents := []Agent{agent("b1", "builder", "", "", 0, 0), agent("b2", "builder", "", "", 1, 0), agent("b3", "builder", "", "", 2, 0)}
	var made []string
	d := x.deps()
	d.Provide = func(_ context.Context, w workspace.Workspace) error {
		if w.Agent == "b2" {
			return errors.New("fatal: a branch named 'skein/b2' already exists")
		}
		made = append(made, w.Agent)
		return nil
	}
	step := func(a string) Action {
		return Action{Do: Worktree, Agent: a, Reason: "agents/" + a + " on skein/" + a + " from origin/main 3f2a9c1", Workspace: &workspace.Workspace{Agent: a}}
	}
	p := Plan{Project: "acme", Actions: []Action{
		step("b1"), {Do: Start, Agent: "b1", Reason: "declared, not running"},
		step("b2"), {Do: Start, Agent: "b2", Reason: "declared, not running"},
		{Do: Blocked, Agent: "b3", Reason: "agents/b3 exists and is not a worktree of /r/acme: nothing written"},
	}}
	res := Apply(ctx, p, agents, nil, d)
	if len(res) != 2 || res[0].Did != ledger.Started || !strings.Contains(res[1].Err, "its folder was not made: fatal: a branch") {
		t.Fatalf("%+v", res)
	}
	if strings.Join(made, " ") != "b1" || strings.Join(x.l.Calls, "; ") != "start b1" {
		t.Errorf("made %v, calls %v", made, x.l.Calls)
	}
	var log []string
	for _, l := range x.lines {
		log = append(log, l.Action+" "+l.Agent+": "+l.Reason)
	}
	want := "worktree b1: agents/b1 on skein/b1 from origin/main 3f2a9c1|started b1: declared, not running|" +
		"failed b2: worktree: fatal: a branch named 'skein/b2' already exists|blocked b3: agents/b3 exists and is not a worktree of /r/acme: nothing written"
	if got := strings.Join(log, "|"); got != want {
		t.Errorf("log:\n%s\nwant\n%s", got, want)
	}
	n := len(x.lines)
	Apply(ctx, Plan{Project: "acme", Actions: p.Actions[4:]}, agents, nil, d)
	if len(x.lines) != n {
		t.Error("a blocked start was logged again with the same reason")
	}
}

// A clone runs before the worktrees that need it, and one that fails
// holds every start on that repo; an include runs after its folder, its
// files logged by name, and one that fails holds its start.
//
// What it costs when this fails: a worktree is added from a clone that is
// not there, or an agent starts without the files its plan named.
func TestACloneAndAnIncludeHoldTheStartsThatNeedThem(t *testing.T) {
	ctx := context.Background()
	x := &applied{l: fakelauncher.New()}
	agents := []Agent{agent("b1", "builder", "", "", 0, 0), agent("b2", "builder", "", "", 1, 0), agent("d1", "builder", "", "", 2, 0)}
	d := x.deps()
	d.Clone = func(_ context.Context, c workspace.Clone) error {
		if c.Repo == "me/docs" {
			return errors.New("git clone: terminal prompts disabled")
		}
		return nil
	}
	d.Provide = func(context.Context, workspace.Workspace) error { return nil }
	d.Include = func(_ context.Context, in workspace.Include) ([]string, error) {
		if filepath.ToSlash(in.Dir) == "/a/b2" {
			return nil, errors.New("copy .env: permission denied")
		}
		return in.Files, nil
	}
	ws := func(a, main string) *workspace.Workspace {
		return &workspace.Workspace{Agent: a, Repo: "me/" + main, Main: "/r/" + main}
	}
	p := Plan{Project: "acme", Actions: []Action{
		{Do: Clone, Agent: "b1", Reason: "me/acme into repos/me/acme", Clone: &workspace.Clone{Repo: "me/acme", Dir: "/r/acme"}},
		{Do: Worktree, Agent: "b1", Reason: "agents/b1", Workspace: ws("b1", "acme")},
		{Do: Include, Agent: "b1", Include: &workspace.Include{Dir: "/a/b1", Files: []string{".env"}}},
		{Do: Start, Agent: "b1"},
		{Do: Worktree, Agent: "b2", Reason: "agents/b2", Workspace: ws("b2", "acme")},
		{Do: Include, Agent: "b2", Include: &workspace.Include{Dir: "/a/b2", Files: []string{".env"}}},
		{Do: Start, Agent: "b2"},
		{Do: Clone, Agent: "d1", Reason: "me/docs into repos/me/docs", Clone: &workspace.Clone{Repo: "me/docs", Dir: "/r/docs"}},
		{Do: Worktree, Agent: "d1", Reason: "agents/d1", Workspace: ws("d1", "docs")},
		{Do: Include, Agent: "d1", Include: &workspace.Include{Dir: "/a/d1", Files: []string{".env"}}},
		{Do: Start, Agent: "d1"},
	}}
	res := Apply(ctx, p, agents, nil, d)
	if len(res) != 3 || res[0].Did != ledger.Started || !strings.Contains(res[1].Err, "copy .env: permission denied") ||
		!strings.Contains(res[2].Err, "me/docs was not cloned: git clone: terminal prompts disabled") {
		t.Fatalf("%+v", res)
	}
	if strings.Join(x.l.Calls, "; ") != "start b1" {
		t.Errorf("calls %v", x.l.Calls)
	}
	var log []string
	for _, l := range x.lines {
		log = append(log, l.Action+" "+l.Agent+": "+l.Reason)
	}
	want := "cloned b1: me/acme into repos/me/acme|worktree b1: agents/b1|included b1: .env into /a/b1|started b1: |worktree b2: agents/b2|" +
		"failed b2: include: copy .env: permission denied|failed d1: clone: git clone: terminal prompts disabled"
	if got := strings.Join(log, "|"); got != want {
		t.Errorf("log:\n%s\nwant\n%s", got, want)
	}
}
