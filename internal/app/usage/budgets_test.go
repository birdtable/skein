package usage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/budget"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// roster is acme's: a hub and a builder.
const roster = `project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 4

[agents]
hub       = { kind = "orchestrator", repo = "acme/hq" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
`

// tree is the roster files given, loaded as config loads them.
func tree(t *testing.T, files map[string]string) (*domainroster.Tree, error) {
	t.Helper()
	root := isolate.TempDir(t)
	for name, body := range files {
		p := filepath.Join(root, "roster", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return rostertree.Load(rostertree.Paths{Roster: filepath.Join(root, "roster", "skein.toml"), Machine: filepath.Join(root, "machine.toml")})
}

func mustTree(t *testing.T, files map[string]string) *domainroster.Tree {
	t.Helper()
	tr, err := tree(t, files)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// Each usage setting's default is read from the one place that defines it: a
// roster that sets no [budgets] has no per_run and no per_item, none and
// never 0, its warn_at is domain/budget's WarnAt, 80, and its windows are
// domain/budget's, the last 24 hours and the last 7 days. A project's
// [budgets] is every agent's, a kind file's budget wins for its own agents,
// and warn_at holds where set.
//
// What it costs when this fails: an agent with no budget reads as one spent
// at 0, or a reviewer kind's small per_run is lost under the project's.
func TestUsageSettingsDefaults(t *testing.T) {
	t.Parallel()
	bare := mustTree(t, map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"})
	b, unread := Budgets(bare, "builder")
	if unread != "" {
		t.Errorf("a roster with no [budgets] read as unread: %s", unread)
	}
	if _, set := b.Limits[read.KeyPerRun]; set {
		t.Errorf("per_run with no [budgets]: %+v", b)
	}
	if _, set := b.Limits[read.KeyPerItem]; set {
		t.Errorf("per_item with no [budgets]: %+v", b)
	}
	if b.WarnAt != 0 || budget.WarnAt != 80 {
		t.Errorf("warn_at with no [budgets] is domain/budget's WarnAt, 80: %d, %d", b.WarnAt, budget.WarnAt)
	}
	if day, week := Windows(b); day != 24*time.Hour || week != 7*24*time.Hour {
		t.Errorf("the windows with no [budgets] are 24h and 7d: %v, %v", day, week)
	}

	set := mustTree(t, map[string]string{
		"skein.toml":            roster + "\n[budgets]\nper_run = { tokens = 2_000_000 }\nper_item = { tokens = 500_000 }\nwarn_at = 90\nday_window = \"12h\"\nweek_window = \"30d\"\n",
		"kinds/builder.toml":    "model = \"opus\"\nbudget = { per_run = { tokens = 300_000 } }\n",
		"kinds/orchestrator.md": "x\n",
	})
	builder, _ := Budgets(set, "builder")
	hub, _ := Budgets(set, "orchestrator")
	if builder.Limits[read.KeyPerRun].Tokens != 300_000 || builder.Limits[read.KeyPerItem].Tokens != 500_000 || builder.WarnAt != 90 {
		t.Errorf("a builder's budgets, its kind's per_run over the project's: %+v", builder)
	}
	if hub.Limits[read.KeyPerRun].Tokens != 2_000_000 || hub.WarnAt != 90 {
		t.Errorf("the hub's budgets, the project's: %+v", hub)
	}
	if day, week := Windows(builder); day != 12*time.Hour || week != 30*24*time.Hour {
		t.Errorf("the windows [budgets] sets: %v, %v", day, week)
	}
}

// A budget's mode is a finding check refuses, naming its line and why: a
// budget warns and never stops, and stopping is a person's call. A malformed
// budget in a kind file is one at its line too, and an agent's budgets from
// such a file are unread, naming it: never none, never a guess.
//
// What it costs when this fails: a roster that still says mode = "refuse"
// believes skein will stop an agent it never stops.
func TestABudgetsModeIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ file, body, want string }{
		{"skein.toml", roster + "\n[budgets]\nper_run = { tokens = 10, mode = \"refuse\" }\n", "skein.toml:11: budgets.per_run: " + read.NoMode},
		{"kinds/builder.toml", "budget = { per_item = { tokens = 0 } }\n", "kinds/builder.toml:1: budget.per_item: tokens is a count, 1 or more"},
	} {
		files := map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"}
		files[c.file] = c.body
		tr := mustTree(t, files)
		if got := strings.Join(BudgetFindings(tr), "\n"); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.file, got, c.want)
		}
		if b, unread := Budgets(tr, "builder"); !strings.Contains(unread, c.want) || b.Limits[read.KeyPerRun].Tokens != 0 {
			t.Errorf("%s: a file with a finding is unread, never a budget: %+v, %q", c.file, b, unread)
		}
	}
}

// skein_overhead is a finding check refuses, naming its line and why: v0.4.0
// removed it, since nothing acted on it. The roster's other budgets read as
// before.
//
// What it costs when this fails: a roster sets skein's own overhead budget
// and believes something holds skein to it.
func TestABudgetsSkeinOverheadIsRefused(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{
		"skein.toml":            roster + "\n[budgets]\nskein_overhead = { tokens_share = 0.03, hook_ms_p99 = 300 }\n",
		"kinds/builder.toml":    "",
		"kinds/orchestrator.md": "x\n",
	})
	want := "skein.toml:11: " + read.Removed
	if got := strings.Join(BudgetFindings(tr), "\n"); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// A roster is budgeted where its project or a kind sets a per_run or a
// per_item: one that sets none shows no budget, and a status or a worker's
// round does not ask the Engine for the month's usage for it.
//
// What it costs when this fails: every round of a fleet with no budget asks
// the Engine for a read of a month of calls to show nothing.
func TestARosterWithNoBudgetIsNotBudgeted(t *testing.T) {
	t.Parallel()
	files := func(project, kind string) map[string]string {
		return map[string]string{"skein.toml": roster + project, "kinds/builder.toml": kind, "kinds/orchestrator.md": "x\n"}
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  bool
	}{
		"none":               {files("", ""), false},
		"only a warn_at":     {files("\n[budgets]\nwarn_at = 90\n", ""), false},
		"the project's run":  {files("\n[budgets]\nper_run = { tokens = 2_000_000 }\n", ""), true},
		"the project's item": {files("\n[budgets]\nper_item = { tokens = 500_000 }\n", ""), true},
		"a kind's run":       {files("", "budget = { per_run = { tokens = 300_000 } }\n"), true},
	} {
		if got := Budgeted(mustTree(t, c.files)); got != c.want {
			t.Errorf("%s: Budgeted is %v, want %v", name, got, c.want)
		}
	}
}
