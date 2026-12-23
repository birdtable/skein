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
