package superset

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/layout"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// recordOf is the record skein keeps of agent's workspace in project.
func recordOf(t *testing.T, records, project, agent string) supersetRecord {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(records, project, "superset", agent+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var r supersetRecord
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// The workspace's layout goes behind one interface, and clone, the
// layout every agent had, is the default: with nothing set a start makes
// the clone workspace it always did and records that clone made it, a
// layout the launcher can't make is refused before anything runs, and
// every layout says what it costs Superset's host in git. A record from
// before layouts, which holds none, is read as clone.
//
// What it costs when this fails: a start makes a workspace no record says
// the layout of, so a later layout change can't tell what to move, or a
// layout nobody built starts an agent in a workspace of no known shape.
func TestALayoutMakesTheWorkspaceAndCloneIsTheDefault(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	records := t.TempDir()
	s := &Launcher{Run: Exec, Records: records}
	h, err := s.Start(ctx, "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if r := recordOf(t, records, "acme", "builder-2"); r.Layout != layout.Clone || r.Workspace == "" {
		t.Errorf("record %+v, want one clone made", r)
	}
	if c := calledSuperset(t, dir); !strings.Contains(c, "--checkout local") {
		t.Errorf("no clone workspace made:\n%s", c)
	}

	// A record from before layouts held none, and is read as clone: a start
	// runs in its workspace as before, and Retire archives it by clone's
	// rule. Otherwise every agent started before layouts is refused as
	// standing in another layout, or makes a second workspace.
	r := recordOf(t, records, "acme", "builder-2")
	r.Layout = ""
	if err := s.writeRecord("acme", "builder-2", r); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx, h, 0); err != nil {
		t.Fatal(err)
	}
	h2, err := s.Start(ctx, "acme", "builder-2", cmd)
	if err != nil || h2.Key != h.Key {
		t.Fatalf("restart: %v, %s, want %s", err, h2.Key, h.Key)
	}
	if n := strings.Count(calledSuperset(t, dir), "workspaces create"); n != 1 {
		t.Errorf("%d workspaces made, want 1", n)
	}
	if err := s.Close(ctx, h2, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Retire(ctx, "acme", h2, settled); err != nil {
		t.Errorf("retire: %v", err)
	}

	s = &Launcher{Run: Exec, Records: t.TempDir(), Layout: func(string) string { return "worktree" }}
	before := calledSuperset(t, dir)
	if _, err := s.Start(ctx, "acme", "builder-3", cmd); err == nil || !strings.Contains(err.Error(), `"worktree" is not a layout skein makes`) {
		t.Errorf("a worktree start: %v", err)
	}
	if calledSuperset(t, dir) != before {
		t.Error("a refused layout ran superset")
	}

	for _, name := range layout.Built() {
		if cost, ok := LayoutCost(name); !ok || cost == "" {
			t.Errorf("%s has no cost", name)
		}
	}
	if _, ok := LayoutCost("worktree"); ok {
		t.Error("worktree, not made, has a cost")
	}
}

// inSessions is a Superset launcher whose agents are each laid out in a
// session workspace, against the fake, with a state folder of its own.
func inSessions(t *testing.T) *Launcher {
	t.Helper()
	return &Launcher{Run: Exec, Records: t.TempDir(), Layout: func(string) string { return layout.Session }}
}

// The session layout against the fake: a start makes a --session
// workspace with no Superset project and no git, tags it skein:<project>
// with workspaces update, since --tag needs --project at create,
// and runs the session in a terminal in the agent's own folder. The record
// holds the workspace and its layout; List finds it by its tag; the next
// start runs in it again; and Retire archives it.
//
// What it costs when this fails: a session start reads a Superset project
// and a checkout it never uses, puts the workspace where List can't find
// it, so each start makes another, or leaves it behind after a clean stop.
func TestASessionWorkspaceHasNoProjectAndIsTaggedThenFoundAgain(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := inSessions(t)
	c := cmd
	c.Dir = filepath.FromSlash("/h/agents/builder-2") // as this system writes it, which is how the record holds it
	h, err := s.Start(ctx, "acme", "builder-2", c)
	if err != nil {
		t.Fatal(err)
	}
	calls := calledSuperset(t, dir)
	for _, want := range []string{
		"workspaces create --local --session --name acme-builder-2 --json",
		"workspaces update " + h.Key + " --local --tag skein:acme --json",
		"terminals create --local --workspace " + h.Key + " --cwd " + c.Dir + " --command ",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("no %q in:\n%s", want, calls)
		}
	}
	for _, never := range []string{"--project", "projects list", "--checkout"} {
		if strings.Contains(calls, never) {
			t.Errorf("a session start ran %q:\n%s", never, calls)
		}
	}
	if r := recordOf(t, s.Records, "acme", "builder-2"); r.Layout != layout.Session || r.Workspace != h.Key || r.Project != "" || r.Dir != c.Dir {
		t.Errorf("record %+v", r)
	}
	hs, err := s.List(ctx, "acme")
	if err != nil || len(hs) != 1 || hs[0].Key != h.Key {
		t.Fatalf("list: %v %+v", err, hs)
	}
	if err := s.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	again, err := s.Start(ctx, "acme", "builder-2", c)
	if err != nil || again.Key != h.Key {
		t.Fatalf("resume: %v, %s, want %s", err, again.Key, h.Key)
	}
	if n := strings.Count(calledSuperset(t, dir), "workspaces create"); n != 1 {
		t.Errorf("%d workspaces made, want 1", n)
	}
	if err := s.Close(ctx, again, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.Retire(ctx, "acme", again, settled); err != nil {
		t.Fatal(err)
	}
	if hs, err := s.List(ctx, "acme"); err != nil || len(hs) != 0 {
		t.Errorf("after retire: %v %+v", err, hs)
	}
	if _, err := os.Stat(filepath.Join(s.Records, "acme", "superset", "builder-2.json")); !os.IsNotExist(err) {
		t.Errorf("retire left the record: %v", err)
	}
}

// A session workspace that can't be tagged is archived again, so no
// untagged workspace is left that List can never find, and the start is
// refused with what went wrong.
//
// What it costs when this fails: each failed start leaves a workspace in
// Superset's sidebar that no record or tag names, and nothing ever archives.
func TestASessionWorkspaceThatCantBeTaggedIsNotKept(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := inSessions(t)
	t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", "workspaces update")
	c := cmd
	c.Dir = "/h/agents/builder-2"
	if _, err := s.Start(ctx, "acme", "builder-2", c); err == nil || !strings.Contains(err.Error(), "tagging") {
		t.Fatalf("an untaggable start: %v", err)
	}
	t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", "")
	if n := strings.Count(calledSuperset(t, dir), "workspaces archive 00000000-0000-4000-8000-000000000001"); n != 1 {
		t.Errorf("the untagged workspace was archived %d times:\n%s", n, calledSuperset(t, dir))
	}
	if _, err := os.Stat(filepath.Join(s.Records, "acme", "superset", "builder-2.json")); !os.IsNotExist(err) {
		t.Errorf("a refused start left a record: %v", err)
	}
	if got, err := s.workspaces(ctx, ""); err != nil || len(got) != 0 {
		t.Errorf("workspaces left: %v %+v", err, got)
	}
}

// The folder guard is the launcher's, whatever the layout: a
// second agent is refused in a folder another runs in, a clone agent and a
// session agent alike, and each in its own folder starts.
//
// What it costs when this fails: two agents of one fleet, one in each
// layout, share a folder and overwrite each other's work.
func TestTheFolderGuardHoldsForEveryLayout(t *testing.T) {
	fakeSuperset(t)
	ctx := context.Background()
	layouts := map[string]string{"hub": layout.Clone, "builder-2": layout.Session, "builder-3": layout.Session}
	s := &Launcher{Run: Exec, Records: t.TempDir(), Layout: func(a string) string { return layouts[a] }}
	// in is cmd in the folder d, written as this system writes a path, which
	// is how a refusal names it.
	in := func(d string) spec.Command { c := cmd; c.Dir = filepath.FromSlash(d); return c }
	if _, err := s.Start(ctx, "acme", "hub", in("/r/acme")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(ctx, "acme", "builder-2", in("/r/acme")); !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "hub runs in "+filepath.FromSlash("/r/acme")+", so builder-2 was not started there") {
		t.Errorf("a session agent in a clone agent's folder: %v", err)
	}
	if _, err := s.Start(ctx, "acme", "builder-2", in("/h/agents/builder-2")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(ctx, "acme", "builder-3", in("/h/agents/builder-2/")); !errors.Is(err, ErrSharedFolder) || !strings.Contains(err.Error(), "builder-2 runs in "+filepath.FromSlash("/h/agents/builder-2")+", so builder-3 was not started there") {
		t.Errorf("a session agent in a session agent's folder: %v", err)
	}
	if _, err := s.Start(ctx, "acme", "builder-3", in("/h/agents/builder-3")); err != nil {
		t.Errorf("builder-3 in its own folder: %v", err)
	}
}

// A start into a workspace that stands in
// another layout than its agent's now moves it: the old one is archived
// once no terminal runs in it, and the new one made in the agent's layout.
// While a terminal still runs in the old one, the start is refused, naming
// it, and nothing is archived or made.
//
// What it costs when this fails: a project switched to session leaves each
// agent's clone workspace behind, recorded nowhere, beside a new one, or a
// start archives a workspace a session still runs in.
func TestAStartIntoAWorkspaceOfAnotherLayoutMovesIt(t *testing.T) {
	dir := fakeSuperset(t)
	ctx := context.Background()
	records := t.TempDir()
	clone := &Launcher{Run: Exec, Records: records}
	c := cmd
	c.Dir = "/h/agents/builder-2"
	h, err := clone.Start(ctx, "acme", "builder-2", c)
	if err != nil {
		t.Fatal(err)
	}
	s := &Launcher{Run: Exec, Records: records, Layout: func(string) string { return layout.Session }}
	if _, err := s.Start(ctx, "acme", "builder-2", c); err == nil || !strings.Contains(err.Error(), "builder-2's workspace acme-builder-2 is to move to session, and a terminal still runs in it") {
		t.Errorf("a start while the old one runs: %v", err)
	}
	if c := calledSuperset(t, dir); strings.Contains(c, "workspaces archive") || strings.Count(c, "workspaces create") != 1 {
		t.Errorf("the refused start archived or made one:\n%s", c)
	}
	if err := clone.Close(ctx, h, time.Second); err != nil {
		t.Fatal(err)
	}
	moved, err := s.Start(ctx, "acme", "builder-2", c)
	if err != nil || moved.Key == h.Key {
		t.Fatalf("the start that moves it: %v %+v", err, moved)
	}
	called := calledSuperset(t, dir)
	if !strings.Contains(called, "workspaces archive "+h.Key) || !strings.Contains(called, "--session") {
		t.Errorf("the move:\n%s", called)
	}
	if rec, _ := s.readRecord("acme", "builder-2"); rec.layoutName() != layout.Session || rec.Workspace != moved.Key {
		t.Errorf("the record: %+v", rec)
	}
}

// Superset 1.40.0 read live: workspaces list prints a workspace's
// tags as one string, and workspaces update as a list, and no answer with
// two tags has been seen, so a tag is read from a string, a list, or a
// string joined by commas. A session workspace lists with no project
// (projectId null), and a listing keeps only the workspaces skein reads
// its project's tag on.
//
// What it costs when this fails: a session workspace skein tagged is not
// found by its tag, so every start makes another, and none is archived.
func TestATagIsReadFromAStringAListOrCommas(t *testing.T) {
	for _, tags := range []string{`"skein:acme"`, `["skein:acme"]`, `"other, skein:acme"`, `["other","skein:acme"]`} {
		var w workspace
		if err := json.Unmarshal([]byte(`{"id":"w","projectId":null,"type":"session","tags":`+tags+`}`), &w); err != nil {
			t.Fatal(err)
		}
		if !w.tagged("skein:acme") || w.tagged("skein:tidy") || w.ProjectID != "" {
			t.Errorf("tags %s: %+v", tags, w)
		}
	}
	// skein keeps a listed workspace only by its own reading of the tag,
	// whatever Superset's --tag filter let through: another project's, and
	// one with no tag, are not acme's.
	r := &recorder{answer: map[string]func() ([]byte, error){
		"superset workspaces list": func() ([]byte, error) {
			return []byte(`[{"id":"s1","projectId":null,"type":"session","tags":["skein:acme"]},
				{"id":"t1","projectId":null,"type":"session","tags":"skein:tidy"},
				{"id":"u1","projectId":"p","type":"local"}]`), nil
		},
	}}
	got, err := (&Launcher{Run: r.run}).workspaces(context.Background(), "acme")
	if w, ok := got["s1"]; err != nil || len(got) != 1 || !ok || w.ProjectID != "" {
		t.Errorf("acme's workspaces from a mixed listing: %v %+v", err, got)
	}
	if !strings.Contains(strings.Join(r.ran, "\n"), "--tag skein:acme") {
		t.Errorf("the listing was not asked by tag: %v", r.ran)
	}
}
