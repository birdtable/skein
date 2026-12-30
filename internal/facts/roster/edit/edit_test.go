package edit

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

const editRoster = `# acme's roster
project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 2 # two at once

# Who works here.
[agents]
builder = { kind = "builder", repo = "acme/shop", summary = "Ships it: team = \"x\" stays words" }
e2e     = { kind = "e2e", team = "core", reports_to = "lead", repo = "acme/shop" }
`

// Each edit changes the one line or table it names, keeps every
// other byte, and parses; a value that holds a key's words is not taken
// for the key.
//
// What it costs when this fails: team or remove rewrites a person's
// comments and layout, or edits a summary that mentions a team.
func TestEditsChangeOnlyTheLineTheyName(t *testing.T) {
	src := []byte(editRoster)
	got, err := SetEntry(src, "builder", map[string]string{"team": "core", "reports_to": "lead"})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(editRoster, `stays words" }`, `stays words", team = "core", reports_to = "lead" }`, 1)
	if string(got) != want {
		t.Errorf("set:\n%s", got)
	}
	back, err := SetEntry(got, "builder", nil, "team", "reports_to")
	if err != nil || string(back) != editRoster {
		t.Errorf("unset did not give the file back (%v):\n%s", err, back)
	}
	// Replace a value in place, and drop the first pair of a line.
	got, _ = SetEntry(src, "e2e", map[string]string{"team": "shop"})
	if !strings.Contains(string(got), `e2e     = { kind = "e2e", team = "shop", reports_to`) {
		t.Errorf("replace:\n%s", got)
	}
	got, _ = SetEntry(src, "e2e", nil, "kind")
	if !strings.Contains(string(got), `e2e     = { team = "core"`) {
		t.Errorf("drop the first:\n%s", got)
	}
	// A new key goes at the end of the braces, where toml-edit puts it.
	got, _ = SetEntry([]byte("[agents]\nx = { repo = \"a/b\" }\ny = {}\n"), "x", map[string]string{"kind": "lead"})
	if !strings.Contains(string(got), `x = { repo = "a/b", kind = "lead" }`) {
		t.Errorf("last:\n%s", got)
	}
	got, _ = SetEntry([]byte("[agents]\ny = {}\n"), "y", map[string]string{"dir": "/w"})
	if !strings.Contains(string(got), `y = { dir = "/w" }`) {
		t.Errorf("into an empty table:\n%s", got)
	}

	got, err = RemoveEntry(src, "e2e")
	if err != nil || strings.Contains(string(got), "e2e") || !strings.Contains(string(got), "builder = {") {
		t.Errorf("remove (%v):\n%s", err, got)
	}
	if EntryText(src, "e2e") != `e2e     = { kind = "e2e", team = "core", reports_to = "lead", repo = "acme/shop" }` || EntryText(src, "nobody") != "" {
		t.Errorf("entry text: %q", EntryText(src, "e2e"))
	}

	got, err = SetTop(src, "cap", "3")
	if err != nil || !strings.Contains(string(got), "cap      = 3 # two at once\n") {
		t.Errorf("set top (%v):\n%s", err, got)
	}
	if _, err := SetTop(src, "home", "x"); err == nil {
		t.Error("a key the file does not have was set")
	}
}

// A team goes in at the end of the file, where toml-edit puts a new
// table, and comes out with its blank line, giving the file back.
func TestATeamGoesInAndComesOutWhole(t *testing.T) {
	src := []byte(editRoster)
	got, err := AddTeam(src, "core", 1, "lead")
	if err != nil {
		t.Fatal(err)
	}
	want := editRoster + "\n[teams.core]\nshare = 1.0\nlead = \"lead\"\n"
	if string(got) != want {
		t.Errorf("add:\n%s", got)
	}
	if set, err := SetTeam(got, "core", 0.5, "hub"); err != nil || string(set) != editRoster+"\n[teams.core]\nshare = 0.5\nlead = \"hub\"\n" {
		t.Errorf("set (%v):\n%s", err, set)
	}
	if set, err := SetTeam(got, "core", 0, ""); err != nil || string(set) != want {
		t.Errorf("a set of nothing changed the file (%v):\n%s", err, set)
	}
	if _, err := SetTeam(src, "core", 1, ""); err == nil {
		t.Error("a team that is not there was set")
	}
	back, err := RemoveTeam(got, "core")
	if err != nil || string(back) != editRoster {
		t.Errorf("remove did not give the file back (%v):\n%s", err, back)
	}
	if _, err := RemoveTeam(src, "core"); err == nil {
		t.Error("a team that is not there was removed")
	}
	// A share that is not whole as it is, after a last line with no newline.
	got, _ = AddTeam([]byte(`project = "acme"`), "shop", 0.5, "")
	if string(got) != "project = \"acme\"\n\n[teams.shop]\nshare = 0.5\n" {
		t.Errorf("at the end:\n%q", got)
	}
	if _, err := AddTeam([]byte(want), "core", 1, ""); err == nil {
		t.Error("a team that is there was added again")
	}
	if ShareText(1) != "1.0" || ShareText(0.25) != "0.25" {
		t.Errorf("share: %s %s", ShareText(1), ShareText(0.25))
	}
}

// An entry an edit can't make one line of is refused with why,
// never half-edited.
func TestAnEntryThatIsNotOneLineIsRefused(t *testing.T) {
	for _, c := range []struct{ src, name, want string }{
		{"[agents.builder]\nkind = \"builder\"\n", "builder", "is an [agents.builder] table"},
		{"[agents]\nbuilder = \"x\"\n", "builder", "is not one line"},
		{"[agents]\nbuilderx = {}\n", "builder", "has no line under [agents]"},
		{"[teams.builder]\nbuilder = {}\n", "builder", "has no line under [agents]"},
	} {
		if _, err := SetEntry([]byte(c.src), c.name, map[string]string{"team": "x"}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.src, err)
		}
		if _, err := RemoveEntry([]byte(c.src), c.name); err == nil {
			t.Errorf("%q: removed", c.src)
		}
	}
	if _, err := SetEntry([]byte("[agents]\nx = {}\n"), "x", map[string]string{"model": "opus"}); err == nil {
		t.Error("a key an [agents] line can't hold was set")
	}
}

// An agent renamed changes its own line, the reports_to that name it and a
// team's lead, and no other byte; a name in use, or one that is not an
// entry, is an error.
//
// What it costs when this fails: skein agent rename leaves a roster whose
// reports_to points at an agent that is no more, or edits a summary that
// quotes the old name.
func TestARenameChangesTheAgentAndWhoNamesIt(t *testing.T) {
	src := []byte(editRoster + `
[teams.core]
lead = "lead"
share = 1
`)
	src = []byte(strings.Replace(string(src), "[agents]\n", "[agents]\nlead    = { kind = \"orchestrator\", team = \"core\", repo = \"acme/shop\", summary = \"Says reports_to = \\\"lead\\\" in words\" }\n", 1))
	got, err := RenameAgent(src, "lead", "chief")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"lead    = { kind", "chief    = { kind",
		`reports_to = "lead", repo`, `reports_to = "chief", repo`,
		`lead = "lead"`, `lead = "chief"`,
	).Replace(string(src))
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if _, err := rostertree.ParseRoster("skein.toml", got); err != nil {
		t.Errorf("the renamed roster does not parse: %v", err)
	}
	if _, err := RenameAgent(src, "lead", "e2e"); err == nil {
		t.Error("a name in use was taken")
	}
	if _, err := RenameAgent(src, "nobody", "chief"); err == nil {
		t.Error("an agent that is not there was renamed")
	}
}

// goldenRoster has what a person's roster has: comments above, beside and
// inside its tables, keys aligned by hand, odd spacing, inline tables and a
// summary that holds a key's words.
const goldenRoster = `# acme's roster: every byte here is the person's
project   =   "acme"   # the project
skein = "0.1"

# How many run at once.
# Raised with a team.
cap       = 2        # two at once

[teams.core]   # the core team
lead  = "hub"
share = 1.0

# Who works here, one line each.
[agents]
hub       = {kind="orchestrator",   team = "core", repo = "acme/shop"}   # the lead

# builder-2 takes what the hub sends.
builder-2 = { kind = "builder", team = "core", reports_to = "hub", repo = "acme/shop", summary = "says reports_to = \"hub\" in words" }

# Machine settings, kept.
[defaults]
model = "opus"   # every agent's
`

// Each edit, through toml-edit, changes only the bytes it names: the
// file after is the file before with that one span replaced.
//
// What it costs when this fails: team, adopt, remove or rename rewrites a
// person's comments, spacing or alignment, which the regexes it replaced
// promised to keep.
func TestEachEditChangesOnlyItsBytes(t *testing.T) {
	t.Parallel()
	src := []byte(goldenRoster)
	edit := func(name string, got []byte, err error, from, to string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Count(goldenRoster, from) != 1 {
			t.Fatalf("%s: %q is not once in the roster", name, from)
		}
		if want := strings.Replace(goldenRoster, from, to, 1); string(got) != want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
		}
	}
	got, err := SetEntry(src, "hub", map[string]string{"team": "web", "dir": "~/w"})
	edit("set entry", got, err, `{kind="orchestrator",   team = "core", repo = "acme/shop"}`, `{kind="orchestrator",   team = "web", repo = "acme/shop", dir = "~/w"}`)
	got, err = SetEntry(src, "builder-2", nil, "reports_to")
	edit("unset", got, err, `team = "core", reports_to = "hub", repo`, `team = "core", repo`)
	got, err = RemoveEntry(src, "hub")
	edit("remove entry", got, err, "hub       = {kind=\"orchestrator\",   team = \"core\", repo = \"acme/shop\"}   # the lead\n", "")
	got, err = RemoveEntry(src, "builder-2")
	edit("remove entry and the comment above it", got, err, "\n# builder-2 takes what the hub sends.\nbuilder-2 = { kind = \"builder\", team = \"core\", reports_to = \"hub\", repo = \"acme/shop\", summary = \"says reports_to = \\\"hub\\\" in words\" }\n", "")
	got, err = AddTeam(src, "web", 0.5, "builder-2")
	edit("add team", got, err, "model = \"opus\"   # every agent's\n", "model = \"opus\"   # every agent's\n\n[teams.web]\nshare = 0.5\nlead = \"builder-2\"\n")
	got, err = RemoveTeam(src, "core")
	edit("remove team", got, err, "\n[teams.core]   # the core team\nlead  = \"hub\"\nshare = 1.0\n", "")
	got, err = SetTop(src, "cap", "3")
	edit("set top", got, err, "cap       = 2        # two", "cap       = 3        # two")
	got, err = RenameAgent(src, "hub", "chief")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(`lead  = "hub"`, `lead  = "chief"`, "hub       = {kind", "chief       = {kind", `reports_to = "hub", repo`, `reports_to = "chief", repo`).Replace(goldenRoster)
	if string(got) != want {
		t.Errorf("rename:\n%s\nwant:\n%s", got, want)
	}
}

// A rename takes the whole name: an agent whose name starts with the old
// one, a reports_to that names it and a team it leads keep theirs.
//
// What it costs when this fails: skein agent rename of builder leaves builder-20's
// reports and team naming an agent that is not theirs.
func TestRenameTakesTheWholeName(t *testing.T) {
	t.Parallel()
	src := `[agents]
builder    = { kind = "builder", team = "core" }
builder-20 = { kind = "builder", team = "web" }
e2e        = { kind = "e2e", team = "core", reports_to = "builder" }
docs       = { kind = "docs", team = "web", reports_to = "builder-20" }

[teams.core]
lead = "builder"

[teams.web]
lead = "builder-20"
`
	got, err := RenameAgent([]byte(src), "builder", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"builder    = {", "builder-2    = {",
		`reports_to = "builder" }`, `reports_to = "builder-2" }`,
		`lead = "builder"`+"\n", `lead = "builder-2"`+"\n",
	).Replace(src)
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
