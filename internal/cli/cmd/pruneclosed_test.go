package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// atRepo is git, which answers each repository in a folder of skein's state
// clean and pushed, once at has returned for it.
type atRepo struct {
	spec.Git
	state string
	at    func(ctx context.Context, dir string)
}

func (g atRepo) Status(ctx context.Context, dir string) (spec.Worktree, error) {
	if !strings.HasPrefix(dir, g.state) {
		return g.Git.Status(ctx, dir)
	}
	g.at(ctx, dir)
	none := 0
	return spec.Worktree{Dirty: &none, Unpushed: &none}, ctx.Err()
}

// oldRepo is a repository in agent's scratch untouched for ten days, whose
// status is read through at.
func oldRepo(t *testing.T, agent, name string, at func(ctx context.Context, dir string)) string {
	t.Helper()
	d := envDirs(t)
	repo := filepath.Join(d.State, "acme", "agents", agent, "scratch", name)
	oldFile(t, filepath.Join(repo, ".git", "HEAD"))
	swap(t, &GitRead, spec.Git(atRepo{Git: GitRead, state: d.State, at: at}))
	return repo
}

// besideOf is a runner of acme's background work, as a fleet's worker makes
// one, with acme's closes handed over to its rounds until the test ends.
func besideOf(t *testing.T, fl *crew) *beside.Runner {
	t.Helper()
	bg := beside.New(t.Context(), fl.Dirs, "acme", time.Now, t.Logf)
	t.Cleanup(loop.TakeClosed("acme"))
	return bg
}

// opened is the fleet p's file names.
func opened(t *testing.T, p *project) *crew {
	t.Helper()
	fl, code := openFleet(envDirs(t), p.file)
	if code != 0 {
		t.Fatalf("the fleet did not open: exit %d", code)
	}
	return fl
}

// Where the fleet's rounds run, a clean stop reads none of its agent's old
// repositories: a round's end starts its prune beside the round. While git
// has not answered for the first of them the stop is done, that round and the
// next end, the fleet's turn is free, and status names the prune.
//
// What it costs when this fails: the round that closes an agent waits on its
// whole scratch, minutes with thousands of old repositories in it, and no
// agent of the fleet starts or stops until it is walked.
func TestAStopsPruneRunsBesideTheRounds(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, oneBuilder)
	r := &retiring{Launcher: p.fake}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return r, nil })
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	asked, answer := make(chan struct{}, 1), make(chan struct{})
	repo := oldRepo(t, "builder", "clone", func(ctx context.Context, _ string) {
		asked <- struct{}{}
		select {
		case <-answer:
		case <-ctx.Done():
		}
	})
	dryRun(t, false)
	fl := opened(t, p)
	bg := besideOf(t, fl)

	tellNextRequest("acme", "builder")
	var out string
	var code int
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		out, code = capture(t, func() int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: settleWait}) })
	}()
	select {
	case <-stopped:
	case <-asked:
		close(answer)
		<-stopped
		t.Fatalf("the stop read its agent's old repositories itself:\n%s", out)
	}
	if code != 0 || !exists(repo) {
		t.Fatalf("exit %d, the old clone is there %v:\n%s", code, exists(repo), out)
	}
	says(t, "the stop", out, "builder's old scratch is pruned beside the rounds")

	out, _ = capture(t, func() int {
		endRound(t.Context(), func() {}, fl, loop.Nudges{}, nil, bg)
		<-asked // git is read, and does not answer until answer closes
		endRound(t.Context(), func() {}, fl, loop.Nudges{}, nil, bg)
		release, ok := loop.Turn(t.Context(), "acme")
		if !ok {
			t.Error("the fleet's turn was not to be had")
		}
		release()
		if ps, err := beside.Kept(fl.Dirs, "acme"); err != nil || len(ps) != 1 || !ps[0].Running() || !strings.HasPrefix(beside.Said(ps[0]), "a stop's prune running since ") {
			t.Errorf("what status reads while the prune runs: %+v, %v", ps, err)
		}
		close(answer)
		bg.Wait()
		return 0
	})
	if exists(repo) {
		t.Errorf("the old clone is still there once its prune ended:\n%s", out)
	}
	says(t, "the prune", out, "delete", "clone", "untouched for 10 days")
}

// An agent started again once its prune was planned keeps every file: by a
// start this process claimed, in the conversation that was closed, whose
// process the close did or did not read, or in a new one. With no start the
// files go, though the list still holds the closed session as it exits.
//
// What it costs when this fails: an agent that is back at work loses the
// clones in its scratch under its own hands.
func TestAStopsPruneKeepsAnAgentStartedAgain(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	const id = "11111111-1111-4111-8111-111111111111" // the session byHand lists, in this process
	claimed := func(t *testing.T, _ *project) {
		t.Helper()
		release, ok := loop.Claim(t.Context(), "acme", "builder")
		if !ok {
			t.Error("the start was not claimed")
		}
		release() // its launch has landed, and no list holds its session yet
	}
	listed := func(t *testing.T, p *project) {
		t.Helper()
		p.byHand(t, filepath.Join(p.home, "agents", "builder"))
	}
	for _, c := range []struct { //nolint:paralleltest // serial: newProject sets the environment
		name   string
		start  func(*testing.T, *project)
		closed loop.Stopping
		goes   bool
	}{
		{"not started", func(*testing.T, *project) {}, loop.Stopping{Session: id, PID: os.Getpid()}, true},
		{"the closed one still listed", listed, loop.Stopping{Session: id, PID: os.Getpid()}, true},
		{"its start claimed", claimed, loop.Stopping{Session: id, PID: os.Getpid()}, false},
		{"its conversation in another process", listed, loop.Stopping{Session: id, PID: 1 << 30}, false},
		{"its conversation, the closed process unread", listed, loop.Stopping{Session: id}, false},
		{"a new conversation", listed, loop.Stopping{Session: "s-closed", PID: 1 << 30}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, oneBuilder)
			repo := oldRepo(t, "builder", "clone", func(context.Context, string) { c.start(t, p) }) // git is read as the plan is made
			dryRun(t, false)
			fl := opened(t, p)
			bg := besideOf(t, fl)
			c.closed.Name, c.closed.Dir = "builder", filepath.Join(p.home, "agents", "builder")
			out, _ := capture(t, func() int {
				pruneStopped(t.Context(), fl, c.closed, true)
				pruneClosed(t.Context(), fl, bg)
				bg.Wait()
				return 0
			})
			if exists(repo) == c.goes || !c.goes && !exists(filepath.Join(repo, ".git", "HEAD")) {
				t.Errorf("the old clone is there %v, want it gone %v:\n%s", exists(repo), c.goes, out)
			}
			if !c.goes {
				says(t, "the prune", out, "builder's old scratch is left to the next prune: builder ")
			}
		})
	}
}

// A close made while an earlier one's prune runs keeps its own: the running
// piece takes it, though no round could start a second.
func TestASecondStopKeepsItsPrune(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, strings.Replace(oneBuilder, "builder = {", "helper = { kind = \"builder\", repo = \"me/acme\" }\nbuilder = {", 1))
	dryRun(t, false)
	var fl *crew
	var bg *beside.Runner
	stop := func(name string) {
		pruneStopped(t.Context(), fl, loop.Stopping{Name: name, Dir: filepath.Join(p.home, "agents", name), Session: "s-" + name, PID: 1 << 30}, true)
		pruneClosed(t.Context(), fl, bg)
	}
	first := oldRepo(t, "builder", "clone", func(context.Context, string) { stop("helper") })
	second := oldFile(t, filepath.Join(envDirs(t).State, "acme", "agents", "helper", "scratch", "old.md"))
	fl = opened(t, p)
	bg = besideOf(t, fl)
	out, _ := capture(t, func() int { stop("builder"); bg.Wait(); return 0 })
	if exists(first) || exists(second) {
		t.Errorf("the first's clone is there %v and the second's file %v, want both gone:\n%s", exists(first), exists(second), out)
	}
}
