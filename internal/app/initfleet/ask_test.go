package initfleet

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder's repo is said as it was read: what was not read is unread, never
// "none" and never "clean".
//
// What it costs when this fails: a person is told their folder has no origin, or
// no changes, by a git that did not answer.
func TestTheReposWordsNeverGuess(t *testing.T) {
	t.Parallel()
	none, one, two := 0, 1, 2
	for want, r := range map[string]Repo{
		"a git repo · origin acme/shop · main, clean":                        {Is: spec.Yes, Origin: "acme/shop", Branch: "main", Changed: &none},
		"a git repo · no origin · main, 1 file changed":                      {Is: spec.Yes, NoOrigin: true, Branch: "main", Changed: &one},
		"in the git repo ~/shop · no origin · main, 2 files changed":         {Is: spec.Yes, Top: "~/shop", NoOrigin: true, Branch: "main", Changed: &two},
		"a git repo · its origin unread · its branch unread, changes unread": {Is: spec.Yes},
		"not a git repo":            {Is: spec.No},
		"a git repo or not: unread": {},
	} {
		if got := r.Words(); got != want {
			t.Errorf("%+v is %q, not %q", r, got, want)
		}
	}
}

// What this computer has is said from what was looked for: a launcher that is
// not here is named only where none is, and a look that failed is unread.
//
// What it costs when this fails: a person is told tmux is missing on a computer
// that runs Superset, or that Claude is signed in when that was not read.
func TestTheToolsWordsNeverGuess(t *testing.T) {
	t.Parallel()
	claude := Tool{Name: "claude", Here: spec.Yes, Version: "2.1.340", Asked: true, Login: spec.Yes}
	tmux, no := Tool{Name: "tmux", Here: spec.Yes, Version: "3.5"}, Tool{Name: "tmux", Here: spec.No}
	with := func(login spec.Tri) Tool { c := claude; c.Login = login; return c }
	for _, c := range []struct {
		agent     Tool
		launchers []Tool
		want      string
	}{
		{claude, []Tool{tmux, {Name: "Superset", Here: spec.Yes}}, "found claude 2.1.340, signed in · tmux 3.5 · Superset"},
		{claude, []Tool{no, {Name: "Superset", Here: spec.Yes}}, "found claude 2.1.340, signed in · Superset"},
		{with(spec.No), []Tool{no, {Name: "Superset", Here: spec.No}}, "found claude 2.1.340, not signed in · no tmux · no Superset"},
		{with(spec.Unread), []Tool{{Name: "tmux"}}, "found claude 2.1.340, sign-in unread · tmux unread"},
		{Tool{Name: "claude", Here: spec.No, Asked: true}, []Tool{no}, "no claude · no tmux"},
	} {
		if got := ToolWords(c.agent, c.launchers); got != c.want {
			t.Errorf("%+v and %+v are %q, not %q", c.agent, c.launchers, got, c.want)
		}
	}
}

// A new fleet's agents work in the repo its folder comes from, in the plan and
// in what is written, under the name typed; an origin that is no owner/name is
// not written into the roster.
//
// What it costs when this fails: a fleet made in a clone starts agents in a repo
// called me/<name>, which is nobody's.
func TestTheMakerTakesTheFoldersOrigin(t *testing.T) {
	t.Parallel()
	origin := "acme/shop"
	m := Maker{RepoAt: func(context.Context, string) Repo { return Repo{Is: spec.Yes, Origin: origin} }}
	dir := isolate.TempDir(t)
	lines, err := m.Plan(t.Context(), Ask{Dir: dir, Name: "tidy"})
	if err != nil || len(lines) != 3 {
		t.Fatalf("the plan is %q, %v", lines, err)
	}
	if _, err := m.Apply(t.Context(), Ask{Dir: dir, Name: "tidy"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	for _, want := range []string{`fleet    = "tidy"`, `builder-1 = { kind = "builder", repo = "acme/shop" }`} {
		if !strings.Contains(body, want) {
			t.Errorf("the roster lacks %s:\n%s", want, body)
		}
	}
	origin = "not a repo's name"
	if lines, err := m.Plan(t.Context(), Ask{Dir: isolate.TempDir(t), Name: "tidy"}); err != nil || len(lines) != 4 {
		t.Errorf("an origin that names no repo plans %q, %v", lines, err)
	}
}
