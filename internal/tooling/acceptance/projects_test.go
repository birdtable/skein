package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// #185. skein projects lists what skein knows and marks a roster that is
// gone; add and forget change nothing without --apply; doctor names a dead
// project; and a bare skein in no project's folder lists them below its help.
//
// What it costs when this fails: a project whose folder was deleted stays in
// every list with no word, or forgetting it needs a hand-edited state file.
func TestProjectsListsAddsForgetsAndNamesTheDeadOnes(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	away, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	from := func(args ...string) clitest.Result { return clitest.RunIn(t, away, env, args...) }
	if r := from("projects"); r.Code != ending.Code(ending.NeedsYou) || !strings.Contains(r.Out(), "skein knows no project yet") {
		t.Errorf("none: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	if r := from("projects", "add", "tidy", roster); !strings.Contains(r.Out(), "would register") {
		t.Errorf("dry add: exit %d:\n%s", r.Code, r.Out())
	}
	if es, _ := registry.ReadFile(filepath.Join(stateOf(env), registry.FileName)); len(es) != 0 {
		t.Fatalf("a dry add wrote %+v", es)
	}
	if r := from("projects", "add", "other", roster, "--apply"); r.Code == 0 {
		t.Errorf("a roster registered under a name it does not hold: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("projects", "add", "tidy", roster, "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("projects"); r.Code != 0 || !strings.Contains(r.Out(), "tidy") || !strings.Contains(r.Out(), "ok") || !strings.Contains(r.Out(), roster) {
		t.Errorf("list: exit %d:\n%s", r.Code, r.Out())
	}

	// A bare skein away from any project lists them below its help.
	if r := from(); r.Code != 0 || !strings.Contains(r.Out(), "registered projects") || !strings.Contains(r.Out(), "tidy") {
		t.Errorf("bare skein: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run(); strings.Contains(r.Out(), "registered projects") {
		t.Errorf("bare skein inside a project lists the others:\n%s", r.Out())
	}

	// The roster goes: the list marks it, doctor names it, forget drops it.
	if err := os.Remove(roster); err != nil {
		t.Fatal(err)
	}
	if r := from("projects"); !strings.Contains(r.Out(), "missing") || !strings.Contains(r.Out(), "projects forget") {
		t.Errorf("a missing roster: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("doctor"); !strings.Contains(r.Out(), "project tidy is missing") {
		t.Errorf("doctor does not name the dead project:\n%s", r.Out())
	}
	if r := from("projects", "forget", "tidy"); !strings.Contains(r.Out(), "forget tidy") {
		t.Errorf("dry forget: exit %d:\n%s", r.Code, r.Out())
	}
	if es, _ := registry.ReadFile(filepath.Join(stateOf(env), registry.FileName)); len(es) != 1 {
		t.Fatalf("a dry forget wrote %+v", es)
	}
	if r := from("projects", "forget", "tidy", "--apply"); r.Code != 0 {
		t.Fatalf("forget: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("projects", "forget", "tidy", "--apply"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("forgetting a project twice: exit %d:\n%s", r.Code, r.Out())
	}
}
