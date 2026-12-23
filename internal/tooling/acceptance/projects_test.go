package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// #185. skein fleet list lists what skein knows and marks a roster that is
// gone; init and remove change nothing without --apply; doctor names a dead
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
	if r := from("fleet", "list"); r.Code != ending.Code(ending.NeedsYou) || !strings.Contains(r.Out(), "skein knows no fleet yet") {
		t.Errorf("none: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	// init registered the fleet; forgotten, it is a second machine's clone
	if r := from("fleet", "remove", "tidy", "--yes"); r.Code != 0 {
		t.Fatalf("forget after init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("fleet", "init", dir, "--dry-run"); !strings.Contains(r.Out(), "would register") {
		t.Errorf("dry add: exit %d:\n%s", r.Code, r.Out())
	}
	if es := enginetest.Registered(t, env); len(es) != 0 {
		t.Fatalf("a dry add wrote %+v", es)
	}
	if r := from("fleet", "init", dir, "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("fleet", "list"); r.Code != 0 || !strings.Contains(r.Out(), "tidy") || !strings.Contains(r.Out(), roster) {
		t.Errorf("list: exit %d:\n%s", r.Code, r.Out())
	}

	// A bare skein off a terminal prints its help alone and ends 0, away
	// from any project or in one: no fleet a script could take for an answer.
	for _, r := range []clitest.Result{from(), run()} {
		if r.Code != 0 || !strings.Contains(r.Out(), "USAGE") || strings.Contains(r.Out(), "tidy") {
			t.Errorf("bare skein: exit %d, want 0 and the help alone:\n%s", r.Code, r.Out())
		}
	}

	// The roster names another fleet: the list marks it and says which.
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Replace(string(b), `"tidy"`, `"shop"`, 1)
	if err := os.WriteFile(roster, []byte(other), 0o600); err != nil || other == string(b) {
		t.Fatalf("the roster still names tidy (%v):\n%s", err, b)
	}
	if r := from("fleet", "list"); !strings.Contains(r.Out(), "renamed") || !strings.Contains(flat(r.Out()), "names the fleet shop now") {
		t.Errorf("a renamed roster: exit %d:\n%s", r.Code, r.Out())
	}

	// The roster goes: the list marks it, doctor names it, forget drops it.
	if err := os.Remove(roster); err != nil {
		t.Fatal(err)
	}
	if r := from("fleet", "list"); !strings.Contains(r.Out(), "missing") || !strings.Contains(r.Out(), "fleet remove") {
		t.Errorf("a missing roster: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("doctor"); !strings.Contains(r.Out(), "fleet tidy is missing") {
		t.Errorf("doctor does not name the dead project:\n%s", r.Out())
	}
	if r := from("fleet", "remove", "tidy", "--dry-run"); !strings.Contains(flat(r.Out()), "would forget tidy") {
		t.Errorf("dry forget: exit %d:\n%s", r.Code, r.Out())
	}
	if es := enginetest.Registered(t, env); len(es) != 1 {
		t.Fatalf("a dry forget wrote %+v", es)
	}
	if r := from("fleet", "remove", "tidy", "--yes"); r.Code != 0 {
		t.Fatalf("forget: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from("fleet", "remove", "tidy", "--yes"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("forgetting a project twice: exit %d:\n%s", r.Code, r.Out())
	}
}
