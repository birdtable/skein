package superset

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// cmdFor is cmd for agent: its own folder and session, so the folder guard
// lets several start.
func cmdFor(agent string) spec.Command {
	c := cmd
	c.Argv = append([]string{}, cmd.Argv...)
	c.Argv[2] = c.Argv[2][:len(c.Argv[2])-len(agent)] + strings.Repeat("a", len(agent))
	c.Dir = "/w/" + agent
	c.Env = map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": agent}
	return c
}

// fiveInAcme is acme's workspaces for the orphan test: builder-2's, old's
// and renamed's idle (renamed's renamed acme-mine), live's running, tree's
// a worktree, and acme-stray made by hand with skein's tag.
func fiveInAcme(t *testing.T) (*Launcher, string, map[string]spec.Handle) {
	t.Helper()
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	hs := map[string]spec.Handle{}
	for _, agent := range []string{"builder-2", "old", "live", "tree", "renamed"} {
		h, err := s.Start(ctx, "acme", agent, cmdFor(agent))
		if err != nil {
			t.Fatal(err)
		}
		hs[agent] = h
		if agent != "live" {
			if err := s.Close(ctx, h, time.Second); err != nil {
				t.Fatal(err)
			}
		}
	}
	for path, b := range map[string]string{filepath.Join(hs["tree"].Key, "type"): "worktree\n", filepath.Join(hs["renamed"].Key, "name"): "acme-mine\n"} {
		if err := os.WriteFile(filepath.Join(dir, "ws", path), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	byHand := exec.Command(os.Getenv("SKEIN_SUPERSET"), "workspaces", "create", "--local", "--project", "p", "--name", "acme-stray", "--tag", "skein:acme", "--checkout", "local", "--json") //nolint:gosec // the test's own fake
	if out, err := byHand.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return s, dir, hs
}

// Orphans against the fake: a workspace skein made for an agent the
// roster no longer declares is named, and archived and forgotten; one whose
// terminal still runs, one on a worktree and one carrying skein's tag that
// skein has no record of making are named and left for a person; a
// declared agent's is never named. One renamed since skein made it is named
// and left too.
//
// What it costs when this fails: a removed agent's workspace stays in
// Superset's sidebar for good, or skein archives a session that still runs,
// a worktree with work in it, or a workspace a person made.
func TestSupersetNamesAndArchivesOrphans(t *testing.T) {
	s, dir, hs := fiveInAcme(t)
	ctx := context.Background()
	gone, live := hs["old"], hs["live"]
	declared := func(agent string) bool { return agent == "builder-2" }

	found, err := s.Orphans(ctx, "acme", declared)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]spec.Orphan{}
	for _, o := range found {
		got[o.Name] = o
	}
	if len(got) != 5 {
		t.Fatalf("orphans: %+v", found)
	}
	if o := got["acme-old"]; o.Agent != "old" || o.Key != gone.Key || o.Kept != "" || o.Live || o.Launcher != "superset" {
		t.Errorf("the idle one: %+v", o)
	}
	for name, want := range map[string]string{
		"acme-live":  "a terminal still runs in it",
		"acme-tree":  "worktree workspace, whose folder an archive removes",
		"acme-stray": "it carries skein's tag, but skein did not make it",
		"acme-mine":  "skein made it as acme-renamed, and it has been renamed since",
	} {
		if o := got[name]; !strings.Contains(o.Kept, want) || o.Live != (name == "acme-live") {
			t.Errorf("%s: %+v", name, o)
		}
	}
	if got["acme-live"].Key != live.Key || got["acme-stray"].Agent != "" || got["acme-mine"].Agent != "renamed" {
		t.Errorf("whose: %+v", got)
	}
	if _, ok := got["acme-builder-2"]; ok {
		t.Error("a declared agent's workspace was named")
	}

	for _, name := range []string{"acme-live", "acme-tree", "acme-stray", "acme-mine"} {
		if err := s.ArchiveOrphan(ctx, "acme", got[name]); !errors.Is(err, spec.ErrKept) {
			t.Errorf("%s archived: %v", name, err)
		}
	}
	if err := s.ArchiveOrphan(ctx, "acme", got["acme-old"]); err != nil {
		t.Fatal(err)
	}
	c := calledSuperset(t, dir)
	if strings.Count(c, "workspaces archive") != 1 || !strings.Contains(c, "workspaces archive "+gone.Key+" --local --json") {
		t.Errorf("the archives:\n%s", c)
	}
	recs, err := s.records("acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := recs["old"]; ok {
		t.Error("the archived workspace's record stays")
	}
	if _, ok := recs["builder-2"]; !ok {
		t.Error("the declared agent's record went")
	}
	after, err := s.Orphans(ctx, "acme", declared)
	if err != nil || len(after) != 4 {
		t.Errorf("after: %v %+v", err, after)
	}
}

// An orphan named a moment ago that a start has taken back since, or
// that is gone, is not archived: ArchiveOrphan reads the workspace again.
//
// What it costs when this fails: setup archives the workspace of an agent
// a person put back in the roster between its plan and its archiving.
func TestSupersetArchivesOnlyAnOrphanItStillIs(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: t.TempDir()}
	h, err := s.Start(ctx, "acme", "old", cmdFor("old"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	none := func(string) bool { return false }
	found, err := s.Orphans(ctx, "acme", none)
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %+v", err, found)
	}
	if _, err := s.Start(ctx, "acme", "old", cmdFor("old")); err != nil { // its terminal runs again
		t.Fatal(err)
	}
	if err := s.ArchiveOrphan(ctx, "acme", found[0]); !errors.Is(err, spec.ErrKept) {
		t.Errorf("a running one archived: %v", err)
	}
	if strings.Contains(calledSuperset(t, dir), "workspaces archive") {
		t.Error("archive was called")
	}
}
