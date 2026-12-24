package edit

import (
	"slices"
	"strings"
	"testing"
)

// A copied setup has the new fleet's name and repo, its agents named by kind
// with every line that named one following, and none of what points at the old
// fleet's own state. A name that is another agent's old one is no clash, and
// the rest, comments too, stays.
//
// What it costs when this fails: a new fleet writes the old one's run log, obeys
// its phase, or starts agents in its repo and folders.
func TestACopiedSetupIsAnotherFleets(t *testing.T) {
	t.Parallel()
	src := `# who is on it
fleet = "acme"
skein = "0.6"
launcher = "tmux"
cap = 3
home = "~/fleets/acme"

[phase]
repo = "acme/plans"
file = "phase.json"

[states.building]
roles = ["*"]

[runs]
repo = "acme/plans"

[teams.core]
share = 1.0
lead = "hub"

[defaults]
model = "opus"

[agents]
hub = { kind = "lead", team = "core" }
builder-2 = { kind = "builder", team = "core", reports_to = "hub", repo = "acme/shop", summary = "the shop's till" } # the till
web = { kind = "builder", team = "core", reports_to = "hub", repo = "acme/web", worktree = "till" }
`
	out, left, err := CopySetup([]byte(src), "tidy", "me/tidy", []Agent{{"hub", "lead", false}, {"builder-2", "builder", true}, {"web", "builder", true}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"home", "phase", "states", "runs"}; !slices.Equal(left, want) {
		t.Errorf("it left out %q, not %q", left, want)
	}
	got := string(out)
	for _, want := range []string{"# who is on it\n", `fleet = "tidy"`, `lead = "lead-1"`, `model = "opus"`,
		`lead-1 = { kind = "lead", team = "core" }`,
		`builder-1 = { kind = "builder", team = "core", reports_to = "lead-1", repo = "me/tidy" }`,
		`builder-2 = { kind = "builder", team = "core", reports_to = "lead-1", repo = "me/tidy" }`} {
		if !strings.Contains(got, want) {
			t.Errorf("the copy lacks %s:\n%s", want, got)
		}
	}
	for _, not := range []string{"acme", "hub", "web", "summary", "worktree", "[phase]", "[runs]"} {
		if strings.Contains(got, not) {
			t.Errorf("the copy still says %s:\n%s", not, got)
		}
	}
}

// A setup whose agent is a table of its own is refused by name, not half copied.
func TestACopyRefusesAnAgentItCannotRename(t *testing.T) {
	t.Parallel()
	src := "fleet = \"acme\"\n\n[agents.hub]\nkind = \"lead\"\n"
	if out, _, err := CopySetup([]byte(src), "tidy", "me/tidy", []Agent{{"hub", "lead", false}}); err == nil || out != nil || !strings.Contains(err.Error(), "hub") {
		t.Errorf("it ends %v with:\n%s", err, out)
	}
}

// A team's own run logs stay with the fleet copied, however the file writes
// them, and are named among what was left out once.
//
// What it costs when this fails: the new fleet's agents write their NOW lines
// into the other fleet's run log.
func TestACopyLeavesATeamsRunLogs(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		teams string
		left  []string
	}{
		"in the team's table":     {"[teams.core]\nshare = 1.0\nruns = { repo = \"acme/plans\", dir = \"core\" }\n", []string{"runs"}},
		"a table of its own":      {"[teams.core]\nshare = 1.0\n\n[teams.core.runs]\nrepo = \"acme/plans\"\n", []string{"runs"}},
		"inline":                  {"teams = { core = { share = 1.0, runs = { repo = \"acme/plans\" } } }\n", []string{"runs"}},
		"beside the fleet's":      {"[runs]\nrepo = \"acme/plans\"\n\n[teams.core]\nshare = 1.0\nruns = { repo = \"acme/plans\" }\n", []string{"runs"}},
		"two teams, one has none": {"[teams.core]\nshare = 0.5\n\n[teams.web]\nshare = 0.5\nruns = { repo = \"acme/plans\" }\n", []string{"runs"}},
		"a team with none":        {"[teams.core]\nshare = 1.0\n", nil},
	} {
		out, left, err := CopySetup([]byte("fleet = \"acme\"\n"+c.teams+"\n[agents]\nhub = { kind = \"lead\", team = \"core\" }\n"), "tidy", "me/tidy", []Agent{{"hub", "lead", false}})
		if err != nil || !slices.Equal(left, c.left) {
			t.Errorf("%s: it left out %q, %v, not %q", name, left, err, c.left)
		}
		if got := string(out); strings.Contains(got, "runs") || strings.Contains(got, "acme") || !strings.Contains(got, "core") {
			t.Errorf("%s: the copy is\n%s", name, got)
		}
	}
}
