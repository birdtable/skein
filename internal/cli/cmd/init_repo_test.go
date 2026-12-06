package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// init refuses a --repo that is not owner/name, and a --project that is not a name,
// ending usage in the roster check's own words, and writes no skein.toml; owner/name is written as
// given (the control).
//
// What it costs when this fails: init --repo tidy writes repo = "tidy", exits 0, and every later
// command that clones or reaches the repo fails on a roster init itself wrote.
func TestInitRefusesARepoThatIsNotOwnerName(t *testing.T) {
	was := con.DryRun()
	con.SetDryRun(false) // --apply: a refusal writes nothing, and the control writes
	t.Cleanup(func() { con.SetDryRun(was) })
	for _, c := range []struct {
		name, project, repo string
		code                int
		says                string
	}{
		{"no slash", "tidy", "tidy", ending.Code(ending.Usage), `agent builder repo "tidy" is not owner/name`},
		{"two slashes", "tidy", "me/tidy/x", ending.Code(ending.Usage), `agent builder repo "me/tidy/x" is not owner/name`},
		{"a dot-dot", "tidy", "me/..", ending.Code(ending.Usage), `agent builder repo "me/.." is not owner/name`},
		{"no owner", "tidy", "/tidy", ending.Code(ending.Usage), `agent builder repo "/tidy" is not owner/name`},
		{"a project that is no name", "Bad", "me/bad", ending.Code(ending.Usage), `project "Bad" is not a name`},
		{"owner/name", "tidy", "me/tidy", 0, "wrote skein.toml"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			out, code := capture(t, func() int {
				return Init(InitOptions{Dir: dir, Project: c.project, Repo: c.repo, Pin: "0.1"})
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
