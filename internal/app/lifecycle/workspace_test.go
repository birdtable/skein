package lifecycle

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/workspace"
)

// fakeReads is a disk and a clone, as gitread would read them.
type fakeReads struct {
	found   map[string]Found
	local   map[string]string
	remote  map[string]string
	def     workspace.Ref
	wts     []Worktree
	err     error
	fetched int
	incl    []string
	has     map[string]bool
	inclErr error
}

func (r *fakeReads) Included(context.Context, string) ([]string, error) { return r.incl, r.inclErr }

func (r *fakeReads) Ignored(context.Context, string) ([]string, error) { return nil, nil }

func (r *fakeReads) Absent(dir string, files []string) []string {
	var out []string
	for _, f := range files {
		if !r.has[filepath.Join(dir, f)] {
			out = append(out, f)
		}
	}
	return out
}

func (r *fakeReads) Look(_, dir string) (Found, error) { return r.found[dir], nil }

func (r *fakeReads) FetchIfOld(context.Context, string, time.Duration, time.Time) (time.Time, error) {
	r.fetched++
	return time.Time{}, errors.New("offline")
}

func (r *fakeReads) Branch(_ context.Context, _, name string) (string, string, error) {
	return r.local[name], r.remote[name], r.err
}

func (r *fakeReads) Default(context.Context, string) (workspace.Ref, error) { return r.def, r.err }

func (r *fakeReads) Worktrees(context.Context, string) ([]Worktree, error) { return r.wts, r.err }

const (
	home     = "/h"
	mainAt   = "3f2a9c1000000000000000000000000000000000"
	branchAt = "b7e1d00000000000000000000000000000000000"
)

// shown is builder-2's folder as a plan line names it (Shown): a path on
// disk, written as this system writes one.
var shown = filepath.Join("agents", "builder-2") //nolint:gochecknoglobals // a fixed value the tests read

func want(agent string) Want {
	return Want{Project: "acme", Agent: agent, Repo: "acme/shop", Main: filepath.Join(home, "repos", "acme", "shop"),
		Dir: filepath.Join(home, "agents", agent), Branch: "skein/" + agent, Agents: filepath.Join(home, "agents")}
}

func reads() *fakeReads {
	return &fakeReads{found: map[string]Found{filepath.Join(home, "repos", "acme", "shop"): Clone}, local: map[string]string{},
		remote: map[string]string{}, def: workspace.Ref{Name: "origin/main", Commit: mainAt}}
}

// The case table, each row once: a missing folder is made on a new
// branch at origin's default, or on the branch the clone or origin has, and
// the line names it; a folder there is used when it is the main clone's
// worktree or a clone of its own, and blocked when it is a file, a folder
// that is no checkout, or another clone's worktree; and nothing is made
// without a main clone, outside the agents folder, inside the main clone,
// on a branch out elsewhere, for an adopted dir or for an agent with no
// repository.
//
// What it costs when this fails: a second agent on a repo waits for a person
// again, a branch's commits are left behind, or skein writes into a folder
// it does not own.
func TestEachRowOfTheCaseTable(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	w := want("builder-2")

	r := reads()
	n := Decide(ctx, r, w, now)
	if n.Blocked != "" || n.Make == nil || !n.Make.New || n.Make.Base.Name != "origin/main" || n.Make.Base.Commit != mainAt || r.fetched != 1 {
		t.Fatalf("new: %+v %+v fetched %d", n, n.Make, r.fetched)
	}
	if got := Line(*n.Make); got != shown+" on skein/builder-2 from origin/main 3f2a9c1" {
		t.Errorf("line: %s", got)
	}

	r.remote["skein/builder-2"] = branchAt
	if n := Decide(ctx, r, w, now); n.Make == nil || n.Make.New || n.Make.Base.Name != "origin/skein/builder-2" || n.Make.Base.Commit != branchAt {
		t.Errorf("origin's: %+v", n.Make)
	}
	r.local["skein/builder-2"] = branchAt
	fetched := r.fetched
	n = Decide(ctx, r, w, now)
	if n.Make == nil || n.Make.New || n.Make.Base.Name != "skein/builder-2" || r.fetched != fetched {
		t.Errorf("the clone's own, which needs no fetch: %+v fetched %d", n.Make, r.fetched-fetched)
	}
	if got := Line(*n.Make); got != shown+" on skein/builder-2, its commits kept, from skein/builder-2 b7e1d00" {
		t.Errorf("line: %s", got)
	}

	for found, words := range map[Found]string{
		File:           "agents/builder-2 is a file",
		Folder:         "agents/builder-2 exists and is not a worktree of /h/repos/acme/shop: nothing written",
		WorktreeElse:   "agents/builder-2 is a worktree of another clone",
		WorktreeOfMain: "",
		Clone:          "",
	} {
		r := reads()
		r.found[w.Dir] = found
		n := Decide(ctx, r, w, now)
		if n.Make != nil || (words == "") != (n.Blocked == "") || !strings.Contains(filepath.ToSlash(n.Blocked), words) {
			t.Errorf("%v there: %+v", found, n)
		}
	}

	r = reads()
	r.wts = []Worktree{{Dir: "/h/agents/old-2", Branch: "skein/builder-2"}}
	if n := Decide(ctx, r, w, now); n.Blocked != "skein/builder-2 is checked out in /h/agents/old-2: nothing written" {
		t.Errorf("a branch out elsewhere: %+v", n)
	}
	other := want("hub")
	other.Dir = filepath.Join(home, "hub")
	if n := Decide(ctx, reads(), other, now); !strings.Contains(filepath.ToSlash(n.Blocked), "a workspace is made only under /h/agents") {
		t.Errorf("outside the agents folder: %+v", n)
	}
	inside := want("builder-2")
	inside.Agents, inside.Dir = filepath.Join(inside.Main, "agents"), filepath.Join(inside.Main, "agents", "builder-2")
	if n := Decide(ctx, reads(), inside, now); !strings.Contains(n.Blocked, "inside acme/shop's main clone") {
		t.Errorf("inside the clone: %+v", n)
	}
	for name, w := range map[string]Want{
		"adopted": {Repo: "acme/shop", Dir: "/elsewhere", Adopted: true},
		"no repo": {Dir: "/elsewhere"},
	} {
		if n := Decide(ctx, reads(), w, now); n.Make != nil || n.Blocked != "" {
			t.Errorf("%s: %+v", name, n)
		}
	}

	none := reads()
	none.def = workspace.Ref{}
	if n := Decide(ctx, none, w, now); !strings.Contains(n.Blocked, "names no default branch") {
		t.Errorf("no origin/HEAD: %+v", n)
	}
	unread := reads()
	unread.err = errors.New("git timed out")
	if n := Decide(ctx, unread, w, now); !strings.Contains(n.Blocked, "could not read its worktrees") {
		t.Errorf("unread: %+v", n)
	}
}

// Through the case table: a folder made gets every ignored
// file .worktreeinclude names, one there as the main clone's worktree the
// ones it lacks and none when it has them all, one after a clone the files
// read once it is there, and a clone of its own none; an include file that
// cannot be read lets the start go without them, saying so.
//
// What it costs when this fails: an agent starts without the .env its
// tests need, or skein copies into a folder it does not own.
func TestTheIgnoredFilesFollowTheFolder(t *testing.T) {
	ctx, now, w := context.Background(), time.Now(), want("builder-2")
	r := reads()
	r.incl = []string{".env", ".npmrc"}
	n := Decide(ctx, r, w, now)
	if n.Make == nil || n.Include == nil || strings.Join(n.Include.Files, " ") != ".env .npmrc" || n.Include.Main != w.Main || n.Include.Dir != w.Dir {
		t.Fatalf("a folder made: %+v", n)
	}
	if got := IncludeLine(*n.Include); got != "2 ignored files into "+shown+" (.env, .npmrc)" {
		t.Errorf("line: %s", got)
	}

	r.found[w.Dir] = WorktreeOfMain
	r.has = map[string]bool{filepath.Join(w.Dir, ".env"): true}
	if n := Decide(ctx, r, w, now); n.Make != nil || n.Include == nil || strings.Join(n.Include.Files, " ") != ".npmrc" {
		t.Errorf("a worktree there lacking one: %+v", n)
	}
	r.has[filepath.Join(w.Dir, ".npmrc")] = true
	if n := Decide(ctx, r, w, now); n.Include != nil {
		t.Errorf("a worktree there with them all: %+v", n.Include)
	}
	r.found[w.Dir] = Clone
	if n := Decide(ctx, r, w, now); n.Include != nil {
		t.Errorf("a clone of its own: %+v", n.Include)
	}

	r = reads()
	delete(r.found, w.Main)
	cl := w
	cl.URL = "https://github.com/acme/shop"
	n = Decide(ctx, r, cl, now)
	if n.Clone == nil || n.Include == nil || n.Include.Files != nil {
		t.Errorf("after a clone: %+v", n)
	} else if got := IncludeLine(*n.Include); got != "the ignored files .worktreeinclude names, if any, into "+shown+", once cloned" {
		t.Errorf("line: %s", got)
	}

	r = reads()
	r.inclErr = errors.New("git ls-files: fatal")
	if n := Decide(ctx, r, w, now); n.Make == nil || n.Include != nil || !strings.Contains(n.Unread, "acme/shop's .worktreeinclude could not be read (git ls-files: fatal): builder-2 starts without its ignored files") {
		t.Errorf("unread: %+v", n)
	}
}

// Through the case table: a missing main clone is cloned first, and
// the folder decided again once it is there; with no URL, or a main clone
// that is not one, the start is blocked; a folder there needs no clone; an
// add_dirs clone is needed only where it is missing.
//
// What it costs when this fails: a person types a clone for every repo, or
// a worktree is added from a folder that is not a clone.
func TestAMissingMainCloneIsClonedFirst(t *testing.T) {
	ctx, now, w := context.Background(), time.Now(), want("builder-2")
	r := reads()
	delete(r.found, w.Main)
	if n := Decide(ctx, r, w, now); !strings.Contains(filepath.ToSlash(n.Blocked), "acme/shop has no main clone at /h/repos/acme/shop, and no URL") {
		t.Errorf("no main clone and no URL: %+v", n)
	}
	cl := w
	cl.URL = "https://github.com/acme/shop"
	n := Decide(ctx, r, cl, now)
	if n.Blocked != "" || n.Clone == nil || *n.Clone != (workspace.Clone{Repo: "acme/shop", URL: cl.URL, Dir: w.Main}) || n.Make == nil || n.Make.Base.Name != "" || r.fetched != 0 {
		t.Fatalf("no main clone: %+v", n)
	}
	if got := Line(*n.Make); got != shown+" on skein/builder-2, from what origin has once cloned" {
		t.Errorf("line: %s", got)
	}
	if got := CloneLine(*n.Clone, home); got != "acme/shop into "+filepath.FromSlash("repos/acme/shop")+" from https://github.com/acme/shop, with the machine's git login" {
		t.Errorf("clone line: %s", got)
	}
	r.found[w.Main] = Folder
	if n := Decide(ctx, r, cl, now); filepath.ToSlash(n.Blocked) != "/h/repos/acme/shop is not a clone of acme/shop, so no worktree is added from it: nothing written" {
		t.Errorf("a main clone that is not one: %+v", n)
	}
	delete(r.found, w.Main)
	r.found[w.Dir] = Clone
	if n := Decide(ctx, r, cl, now); n.Make != nil || n.Clone != nil || n.Blocked != "" {
		t.Errorf("a folder there needs no main clone: %+v", n)
	}
	if c, err := CloneNeed(r, "acme/docs", "https://github.com/acme/docs", "/h/repos/acme/docs"); err != nil || c == nil || filepath.ToSlash(c.Dir) != "/h/repos/acme/docs" {
		t.Errorf("an add_dirs clone that is missing: %+v %v", c, err)
	}
	if c, err := CloneNeed(r, "acme/shop", "u", w.Dir); err != nil || c != nil {
		t.Errorf("an add_dirs clone that is there: %+v %v", c, err)
	}

}
