package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// init refuses a --repo that is not owner/name, and a --project that is not a name,
// ending usage in the roster check's own words, and writes no skein.toml; owner/name is written as
// given (the control).
//
// What it costs when this fails: init --repo tidy writes repo = "tidy", exits 0, and every later
// command that clones or reaches the repo fails on a roster init itself wrote.
func TestInitRefusesARepoThatIsNotOwnerName(t *testing.T) {
	was := con.DryRun()
	con.SetDryRun(false) //: a refusal writes nothing, and the control writes
	t.Cleanup(func() { con.SetDryRun(was) })
	for _, c := range []struct {
		name, project, repo string
		code                int
		says                string
	}{
		{"no slash", "tidy", "tidy", ending.Code(ending.Usage), `agent builder-1 repo "tidy" is not owner/name`},
		{"two slashes", "tidy", "me/tidy/x", ending.Code(ending.Usage), `agent builder-1 repo "me/tidy/x" is not owner/name`},
		{"a dot-dot", "tidy", "me/..", ending.Code(ending.Usage), `agent builder-1 repo "me/.." is not owner/name`},
		{"no owner", "tidy", "/tidy", ending.Code(ending.Usage), `agent builder-1 repo "/tidy" is not owner/name`},
		{"a project that is no name", "Bad", "me/bad", ending.Code(ending.Usage), `fleet "Bad" is not a name`},
		{"owner/name", "tidy", "me/tidy", 0, "wrote skein.toml"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			out, code := capture(t, func() int {
				return Init(t.Context(), InitOptions{Dir: dir, Project: c.project, Repo: c.repo, Pin: "0.1"})
			})
			if code != c.code || !strings.Contains(out, c.says) {
				t.Errorf("init --project %s --repo %s: exit %d, want %d saying %q:\n%s", c.project, c.repo, code, c.code, c.says, out)
			}
			_, err := os.Stat(filepath.Join(dir, "skein.toml"))
			if wrote := err == nil; wrote != (c.code == 0) {
				t.Errorf("skein.toml written: %v, want %v", wrote, c.code == 0)
			}
		})
	}
}

// A plan of init is worked out without writing: the folder holds nothing after
// PlanInit, only Apply writes the roster and the run log, and a folder with a
// roster is refused by the plan, before any write.
//
// What it costs when this fails: the app's "What it writes" step, which shows
// this plan, would write the fleet before "Set it up" was chosen.
func TestPlanInitWritesNothingUntilApply(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	p, err := initfleet.Make(initfleet.Options{Dir: dir, Project: "acme", Repo: "me/acme", Pin: "v0.4.1", Team: 2})
	if err != nil {
		t.Fatalf("initfleet.Make: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("the plan wrote %d entries into the folder", len(left))
	}
	if !strings.Contains(p.What, "2 agents") || len(p.Body) == 0 {
		t.Errorf("plan = %q, body %d bytes", p.What, len(p.Body))
	}
	if err := p.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, f := range []string{p.Toml, filepath.Join(dir, p.Runlog)} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("Apply left %s unwritten: %v", f, err)
		}
	}
	if _, err := initfleet.Make(initfleet.Options{Dir: dir, Project: "acme", Pin: "v0.4.1"}); err == nil {
		t.Error("a folder with a roster was planned over")
	}
}
