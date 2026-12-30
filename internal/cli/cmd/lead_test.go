package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// ledRoster is acme: hub over a team of three under shop-lead, and helper on
// no team.
const ledRoster = `project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 4

[agents]
hub       = { kind = "builder", repo = "me/acme" }
shop-lead = { kind = "builder", repo = "me/acme", team = "shop", reports_to = "hub" }
builder-2 = { kind = "builder", repo = "me/acme", team = "shop", reports_to = "shop-lead" }
web       = { kind = "builder", repo = "me/acme", team = "shop", reports_to = "builder-2" }
helper    = { kind = "builder", repo = "me/acme", reports_to = "hub" }

[teams.shop]
share = 0.5
lead  = "shop-lead"
`

// led is a confined machine with ledRoster on it, and the roster's path.
func led(t *testing.T) string {
	t.Helper()
	roster, _ := grow(t, &fakeLife{})
	if err := os.WriteFile(roster, []byte(ledRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	return roster
}

// reportsIn is each agent of the roster at file with who it reports to, and the
// lead of team shop.
func reportsIn(t *testing.T, file string) string {
	t.Helper()
	f, err := rostertree.LoadRoster(envDirs(t), file)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{"shop:" + f.Teams["shop"].Lead}
	for _, a := range f.Agents {
		out = append(out, a.Name+">"+a.Parent())
	}
	return strings.Join(out, " ")
}

// team show says one team from skein.toml: its lead, its agents and what its
// share is of the cap. A team the fleet lacks is refused.
//
// What it costs when this fails: a person reads a share that is not what a
// start is held to.
func TestGoldenTeamShow(t *testing.T) { //nolint:paralleltest // serial: grow sets the environment and swaps the package's seams
	roster, d := led(t), envDirs(t)
	out, code := capture(t, func() int { return ShowTeam(d, roster, "shop", false) })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	golden(t, "team-show.txt", out)
	out, code = capture(t, func() int { return ShowTeam(d, roster, "shop", true) })
	if code != 0 {
		t.Fatalf("--json: exit %d:\n%s", code, out)
	}
	golden(t, "team-show.json", out)
	if out, code := capture(t, func() int { return ShowTeam(d, roster, "core", false) }); code != ending.Code(ending.Usage) || !strings.Contains(out, "acme has no team called core") {
		t.Errorf("a team it lacks: exit %d:\n%s", code, out)
	}
}

// A team that is there takes another lead: the new one reports to whoever the
// old one did, and the old one and those under it report to the new one. One
// on no team joins it, and one above the old lead stays where it is. A dry run
// says the same and writes nothing.
//
// What it costs when this fails: a change of lead leaves the team under the
// one that was relieved, or two agents each under the other.
func TestATeamTakesAnotherLead(t *testing.T) { //nolint:paralleltest // serial: grow sets the environment and swaps the package's seams
	for _, c := range []struct{ name, lead, want string }{ //nolint:paralleltest // serial, as the test is
		{"one of its own", "builder-2", "shop:builder-2 hub>operator shop-lead>builder-2 builder-2>hub web>builder-2 helper>hub"},
		{"one under another of its own", "web", "shop:web hub>operator shop-lead>web builder-2>web web>hub helper>hub"},
		{"one on no team", "helper", "shop:helper hub>operator shop-lead>helper builder-2>helper web>builder-2 helper>hub"},
		{"the one above it", "hub", "shop:hub hub>operator shop-lead>hub builder-2>hub web>builder-2 helper>hub"},
	} {
		t.Run(c.name, func(t *testing.T) {
			roster := led(t)
			dryRun(t, true)
			out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "shop", Lead: c.lead}) })
			if b, err := os.ReadFile(roster); err != nil || code != 0 || string(b) != ledRoster || !strings.Contains(out, "shop-lead → "+c.lead) {
				t.Fatalf("a dry run wrote, or failed (exit %d, %v):\n%s", code, err, out)
			}
			con.SetDryRun(false)
			if out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "shop", Lead: c.lead}) }); code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			if got := reportsIn(t, roster); got != c.want {
				t.Errorf("the tree is\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

// A team whose old lead reports to another of its agents keeps that one above
// the new lead: it reports to nobody but the person, and is not put under the
// lead it is over.
//
// What it costs when this fails: a change of lead is planned as a loop, and is
// refused as a bug of skein's.
func TestATeamsTopStaysAboveItsNewLead(t *testing.T) { //nolint:paralleltest // serial: grow sets the environment and swaps the package's seams
	roster := led(t)
	src := strings.Replace(ledRoster, `hub       = { kind = "builder", repo = "me/acme" }`, `hub       = { kind = "builder", repo = "me/acme", team = "shop" }`, 1)
	if err := os.WriteFile(roster, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	if out, code := capture(t, func() int { return Team(t.Context(), TeamOptions{File: roster, Team: "shop", Lead: "builder-2"}) }); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got, want := reportsIn(t, roster), "shop:builder-2 hub>operator shop-lead>builder-2 builder-2>hub web>builder-2 helper>hub"; got != want {
		t.Errorf("the tree is\n%s\nwant\n%s", got, want)
	}
}

// What a change of a team or a lead refuses, each with its reason, and what it
// answers where nothing changes: the file is as it was.
//
// What it costs when this fails: a loop in who reports to whom is written, and
// every command on the fleet then refuses its roster.
func TestALeadThatCannotBeIsRefused(t *testing.T) { //nolint:paralleltest // serial: grow sets the environment and swaps the package's seams
	roster, d := led(t), envDirs(t)
	dryRun(t, false)
	team := func(o TeamOptions) func() int {
		o.File, o.Team = roster, "shop"
		return func() int { return Team(t.Context(), o) }
	}
	update := func(name, lead string) func() int {
		return func() int { return Update(t.Context(), d, UpdateOptions{File: roster, Name: name, Lead: lead}) }
	}
	for _, c := range []struct {
		name string
		run  func() int
		kind string
		want string
	}{
		{"nothing named", team(TeamOptions{}), ending.Usage, "name what changes"},
		{"a lead nobody is", team(TeamOptions{Lead: "nobody"}), ending.Usage, "nobody is not in skein.toml"},
		{"a share past the cap", team(TeamOptions{Share: 2}), ending.Usage, "--share 2 is not above 0"},
		{"the team as it is", team(TeamOptions{Lead: "shop-lead", Share: 0.5, Cap: 4}), "", "nothing changed"},
		{"an agent nobody is", update("nobody", "hub"), ending.Usage, "no agent called nobody"},
		{"a lead nobody is, for an agent", update("web", "nobody"), ending.Usage, "no agent called nobody to report to"},
		{"itself", update("hub", "hub"), ending.Usage, "can't report to itself"},
		{"one under it", update("hub", "web"), ending.Usage, "web is under hub already"},
		{"no lead", update("hub", ""), ending.Usage, "name who hub reports to"},
		{"who it reports to", update("web", "builder-2"), "", "reports to builder-2 already"},
	} {
		out, code := capture(t, c.run)
		want := 0
		if c.kind != "" {
			want = ending.Code(c.kind)
		}
		if b, err := os.ReadFile(roster); err != nil || code != want || !strings.Contains(out, c.want) || string(b) != ledRoster {
			t.Errorf("%s: exit %d, want %d and %q (%v):\n%s", c.name, code, want, c.want, err, out)
		}
	}
}

// agent update has one agent report to another, or to nobody but the person,
// and leaves every other line as it is.
//
// What it costs when this fails: an agent's questions and its stand-down go to
// the lead it was taken from.
func TestAnAgentReportsToAnother(t *testing.T) { //nolint:paralleltest // serial: grow sets the environment and swaps the package's seams
	roster, d := led(t), envDirs(t)
	was := `web       = { kind = "builder", repo = "me/acme", team = "shop", reports_to = "builder-2" }`
	for _, c := range []struct{ lead, line string }{
		{"shop-lead", strings.Replace(was, "builder-2", "shop-lead", 1)},
		{domainroster.Operator, strings.Replace(was, `, reports_to = "builder-2"`, "", 1)},
	} {
		if err := os.WriteFile(roster, []byte(ledRoster), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, dry := range []bool{true, false} {
			dryRun(t, dry)
			out, code := capture(t, func() int { return Update(t.Context(), d, UpdateOptions{File: roster, Name: "web", Lead: c.lead}) })
			want := ledRoster
			if !dry {
				want = strings.Replace(ledRoster, was, c.line, 1)
			}
			if b, err := os.ReadFile(roster); err != nil || code != 0 || string(b) != want || !strings.Contains(out, "reports to builder-2 → "+c.lead) {
				t.Errorf("--lead %s, dry %v: exit %d, %v:\n%s\n%s", c.lead, dry, code, err, out, b)
			}
		}
	}
}
