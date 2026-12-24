package roster_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/fixtures"
)

// The two examples the design gives are the schema's first readers: if either
// stops parsing, the design and the code disagree about what skein.toml is.
func TestTheDesignsExamplesParse(t *testing.T) {
	for _, name := range []string{fixtures.Roster("acme"), fixtures.Roster("tidy")} {
		f, err := rostertree.LoadRoster(paths.Dirs{}, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(f.Agents) == 0 {
			t.Errorf("%s: no agents read", name)
		}
	}
	f, err := rostertree.LoadRoster(paths.Dirs{}, fixtures.Roster("acme"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Cap != 12 || f.Agents[0].Repo != "acme/hq" || f.Teams["shop"].Lead != "shop-lead" {
		t.Errorf("read wrong: cap %d, repo %q, lead %q", f.Cap, f.Agents[0].Repo, f.Teams["shop"].Lead)
	}
	if got := f.Agents[2].Parent(); got != "shop-lead" {
		t.Errorf("builder-2 reports to %q", got)
	}
	if got := f.Agents[0].Parent(); got != formation.Operator {
		t.Errorf("hub, with no reports_to, reports to %q", got)
	}
	if f.Agents[0].Summary == "" || f.Agents[1].Summary != "" {
		t.Errorf("summary read wrong: %q %q", f.Agents[0].Summary, f.Agents[1].Summary)
	}
}

const base = `fleet    = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 2
`

const builder = `
[[agent]]
name     = "builder"
role     = "builder"
repo     = "acme/shop"
worktree = "builder"
`

// An unknown key is refused in the security class, where a typo read as
// the default leaves a guard off, and anywhere else is a warning with its
// line and the key it likely meant, the file read past it.
func TestAnUnknownKeyIsRefusedOnlyInTheSecurityClass(t *testing.T) {
	t.Parallel()
	warned := map[string]string{
		"capp = 3\n" + base + builder:                                    "1: capp is not a key skein knows (expected a top-level key). Did you mean cap?",
		base + builder + "idel_timeout = \"30m\"\n":                      "11: agent.idel_timeout is not a key skein knows (expected a key of [[agent]]). Did you mean idle_timeout?",
		base + builder + "context_limit = 200_000\n":                     "11: agent.context_limit is not a key skein knows (expected a key of [[agent]])",
		base + builder + "\n[teams.core]\nshare = 0.5\nlaed = \"hub\"\n": "14: teams.core.laed is not a key skein knows (expected a key of [teams.core]). Did you mean lead?",
		// a misspelt table: the nearest is for the table, not the key under it
		base + builder + "\n[teamz.core]\nshare = 0.5\n": "12: teamz.core is not a key skein knows (expected a top-level key). Did you mean teams?",
	}
	for src, want := range warned {
		f, err := rostertree.ParseRoster("skein.toml", []byte(src))
		if err != nil {
			t.Errorf("%q: refused: %v", src, err)
			continue
		}
		if u := f.Unknown(); len(u) != 1 || fmt.Sprintf("%d: %s", u[0].Line, u[0].Msg) != want {
			t.Errorf("%q: warned %+v, want %q", src, u, want)
		}
	}
	refused := map[string]string{
		base + builder + "\n[rules.irreversible]\ntagz = [\"x\"]\n": "rules.irreversible.tagz is not a key skein knows (expected a key of [rules.irreversible])",
		"protected_path = [\"x\"]\n" + base + builder:               "skein.toml:1: protected_path is not a key skein knows (expected a top-level key)",
		// a misspelt security table is refused as its keys are
		base + builder + "\n[rulez.irreversible]\ntags = [\"x\"]\n": "skein.toml:12: rulez.irreversible is not a key skein knows (expected a top-level key). Did you mean rules?",
	}
	for src, want := range refused {
		if _, err := rostertree.ParseRoster("skein.toml", []byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", src, err, want)
		}
	}
	if f, err := rostertree.ParseRoster("skein.toml", []byte(base+builder)); err != nil || len(f.Unknown()) != 0 {
		t.Errorf("a clean roster: %v %+v", err, f)
	}
}

// Each broken file is refused with a message that names the file, the line
// where one can be found, and what is wrong. A file skein cannot read is never
// read as the defaults.
func TestABrokenFormationIsRefusedWithWhatIsWrong(t *testing.T) {
	cases := []struct {
		name, toml, want string
	}{
		{"not toml", "project = ", "skein.toml:1:"},
		{"no project", strings.Replace(base, `fleet    = "acme"`, "", 1) + builder, "fleet, the fleet's name, is not set"},
		{"unknown launcher", strings.Replace(base, `"tmux"`, `"screen"`, 1) + builder, `launcher "screen" is not one of tmux, superset, orca, claude`},
		{"no cap", strings.Replace(base, "cap      = 2", "cap = 0", 1) + builder, "cap is 0"},
		{"twice", base + builder + strings.Replace(builder, `worktree = "builder"`, `worktree = "b2"`, 1), "agent builder is declared twice"},
		{"no worktree", base + strings.Replace(builder, `worktree = "builder"`, "", 1), "needs a repo and a worktree of its own"},
		{"shared worktree", base + builder + strings.Replace(builder, `name     = "builder"`, `name     = "builder-2"`, 1), "share the worktree builder"},
		// the line where it can be found: 6, the [[agent]] header
		{"bad idle", base + builder + "idle_timeout = \"soon\"\n", `skein.toml:6: agent builder: idle_timeout "soon" is not a time`},
		{"bad held note ttl", base + "held_note_ttl = \"soon\"\n" + builder, `held_note_ttl "soon" is not a time`},
		{"bad start", base + builder + "start = \"sometimes\"\n", `start "sometimes" is not one of`},
		{"small context", base + builder + "context = 50_000\n", "context 50000 is outside 100000 to 1000000"},
		{"big context", base + builder + "context = 2_000_000\n", "context 2000000 is outside"},
		{"bad runtime", base + builder + "runtime = \"aider\"\n", `runtime "aider" is not one of claude`},
		{"bad name", base + strings.Replace(builder, `"builder"`, `"Builder 2"`, 1), `"Builder 2" is not a name`},
		{"agent called operator", base + strings.Replace(builder, `name     = "builder"`, `name     = "operator"`, 1), `"operator" is not a name`},
		{"unknown parent", base + builder + "reports_to = \"lead\"\n", "reports to lead, which is neither an agent nor the operator"},
		{"unknown team", base + builder + "team = \"shop\"\n", "team shop, which has no [teams.shop]"},
		{"kind with a ttl", base + builder + "\n[[kind]]\nname = \"scout\"\nmax = 1\nttl = \"20m\"\n", "ttl was removed in v0.4.0"},
		{"kind named like an agent", base + builder + "\n[[kind]]\nname = \"builder\"\nmax = 1\n", "kind builder has the name of another kind or agent"},
		{"summary of two lines", base + builder + "summary = \"one\\ntwo\"\n", "summary is one line"},
		{"summary too long", base + builder + "summary = \"" + strings.Repeat("a", formation.MaxSummary+1) + "\"\n", "is 201 characters"},
		{"summary padded", base + builder + "summary = \" ships \"\n", "summary starts or ends with a space"},
		{"summary with a bell", base + builder + "summary = \"ring\\u0007\"\n", "summary holds a control character"},
		{"kind summary", base + builder + "\n[[kind]]\nname = \"scout\"\nmax = 1\nsummary = \"a\\nb\"\n", "kind scout: summary is one line"},
		{"phase half set", base + builder + "\n[phase]\nrepo = \"acme/hq\"\n", "[phase] needs both repo and file"},
	}
	for _, c := range cases {
		_, err := rostertree.ParseRoster("skein.toml", []byte(c.toml))
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), "skein.toml") {
			t.Errorf("%s: %v\nwant it to name the file and say %q", c.name, err, c.want)
		}
	}
}

// The tree rules of the design's hierarchy, each against a roster that
// breaks it.
func TestTheRosterIsOneCleanTree(t *testing.T) {
	agent := func(name, team, parent string) string {
		s := "\n[[agent]]\nname = \"" + name + "\"\nrole = \"builder\"\nrepo = \"acme/shop\"\nworktree = \"" + name + "\"\n"
		if team != "" {
			s += "team = \"" + team + "\"\n"
		}
		if parent != "" {
			s += "reports_to = \"" + parent + "\"\n"
		}
		return s
	}
	cases := []struct {
		name, toml, want string
	}{
		{"a loop", base + agent("a", "", "b") + agent("b", "", "a"), "reporting loop"},
		{"a loop of one", base + agent("a", "", "a"), "reporting loop"},
		{"two without a lead", base + "[teams.shop]\nshare = 0.5\n" + agent("a", "shop", "") + agent("b", "shop", ""), "team shop runs 2 agents and has no lead"},
		{"a lead of one", base + "[teams.shop]\nshare = 0.5\nlead = \"a\"\n" + agent("a", "shop", ""), "a team of one has no lead"},
		{"a lead from elsewhere", base + "[teams.shop]\nshare = 0.5\nlead = \"c\"\n" + agent("a", "shop", "") + agent("b", "shop", "") + agent("c", "", ""), "lead c is not one of its agents"},
		{"a share of nothing", base + "[teams.shop]\nshare = 0\n" + agent("a", "shop", ""), "share 0 is not above 0"},
	}
	for _, c := range cases {
		_, err := rostertree.ParseRoster("skein.toml", []byte(c.toml))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	ok := base + "[teams.shop]\nshare = 0.5\nlead = \"lead\"\n" + agent("lead", "shop", "") + agent("b", "shop", "lead")
	if _, err := rostertree.ParseRoster("skein.toml", []byte(ok)); err != nil {
		t.Errorf("a clean tree was refused: %v", err)
	}
}

// Every problem in a file is reported in one run, so fixing a roster is not
// one run per mistake.
func TestEveryProblemIsReportedAtOnce(t *testing.T) {
	_, err := rostertree.ParseRoster("skein.toml", []byte(`launcher = "screen"`+"\n"))
	if err == nil {
		t.Fatal("accepted")
	}
	for _, want := range []string{"fleet, the fleet's name, is not set", "skein, the version", "launcher \"screen\"", "cap is 0"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("lacks %q:\n%v", want, err)
		}
	}
}

// What init writes is a formation skein reads back without a complaint.
func TestTheStarterIsAValidFormation(t *testing.T) {
	f, err := rostertree.ParseRoster("skein.toml", formation.Starter("tidy", "0.1", "me/tidy"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Cap != 1 || len(f.Agents) != 1 || f.Agents[0].Name != "builder-1" || f.Launcher != "tmux" {
		t.Errorf("%+v", f)
	}
	if kids := f.Children(formation.Operator); len(kids) != 1 {
		t.Errorf("the builder should report to the operator: %v", kids)
	}
}

// Paths are derived from home, so a roster moves between machines unchanged
// (D13): <home>/agents/<name>, an agent's own dir where it adopts one, and
// home's default under XDG_DATA_HOME, with ~ the person's home.
func TestAnAgentsFolderComesFromHome(t *testing.T) {
	t.Parallel()
	const home = "/home/someone"
	d := paths.Dirs{Home: home, Data: home + "/.local/share/skein"}
	f := &formation.Formation{Project: "acme"}
	for _, c := range []struct {
		home string
		a    formation.Agent
		want string
	}{
		{"", formation.Agent{Name: "hub"}, home + "/.local/share/skein/acme/agents/hub"},
		{"~/skein/acme", formation.Agent{Name: "hub"}, home + "/skein/acme/agents/hub"},
		{"/srv/acme/", formation.Agent{Name: "builder-2"}, "/srv/acme/agents/builder-2"},
		{"~/skein/acme", formation.Agent{Name: "old", Dir: "~/old/place"}, home + "/old/place"},
	} {
		f.Home = c.home
		if got, err := f.AgentDir(d, c.a); err != nil || got != filepath.FromSlash(c.want) {
			t.Errorf("home %q, %s: %s %v, want %s", c.home, c.a.Name, got, err, c.want)
		}
	}
	d.Data = "/data/skein"
	f.Home = ""
	if got, _ := f.HomeDir(d); got != filepath.FromSlash("/data/skein/acme") {
		t.Errorf("%s", got)
	}
}

// An agent's or a kind's account is auto or a label; a path or an email is
// refused by check, so no roster carries a person's user name (R7).
func TestAnAccountIsALabel(t *testing.T) {
	base := "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n" +
		"[[agent]]\nname = \"hub\"\nrole = \"hub\"\nrepo = \"acme/hq\"\nworktree = \"hub\"\naccount = %q\n" +
		"[[kind]]\nname = \"scout\"\nmax = 1\naccount = %q\n"
	for _, ok := range []string{"auto", "work", "account-3", "3"} {
		if _, err := rostertree.ParseRoster("skein.toml", []byte(fmt.Sprintf(base, ok, ok))); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"~/.claude-work", "sam@example.com", "Work", "-x"} {
		if _, err := rostertree.ParseRoster("skein.toml", []byte(fmt.Sprintf(base, bad, "auto"))); err == nil {
			t.Errorf("agent account %q was let through", bad)
		}
		if _, err := rostertree.ParseRoster("skein.toml", []byte(fmt.Sprintf(base, "auto", bad))); err == nil {
			t.Errorf("kind account %q was let through", bad)
		}
	}
}

// [agents] is the roster one line an agent: each line is
// an agent in the file's order, after any [[agent]] block, its kind its
// role and its name its worktree unless it says otherwise, and every rule
// of the tree holds for it as for a block.
func TestAnAgentsLineIsAnAgent(t *testing.T) {
	f, err := rostertree.ParseRoster("skein.toml", []byte(base+builder+"\n[defaults]\nmodel = \"opus\"\n\n[agents]\n"+
		"hub = { kind = \"orchestrator\", repo = \"acme/hq\" }\n"+
		"web = { kind = \"builder\", reports_to = \"hub\", repo = \"acme/web\", worktree = \"w\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Agents) != 3 || f.Agents[1].Name != "hub" || f.Agents[2].Name != "web" {
		t.Fatalf("agents: %+v", f.Agents)
	}
	if hub := f.Agents[1]; !hub.Entry() || hub.Role != "orchestrator" || hub.Worktree != "hub" || f.Agents[0].Entry() {
		t.Errorf("hub: %+v", hub)
	}
	if web := f.Agents[2]; web.Parent() != "hub" || web.Worktree != "w" {
		t.Errorf("web: %+v", web)
	}
	for _, c := range []struct{ toml, want string }{
		{"[agents]\nhub = { repo = \"acme/hq\" }\n", "skein.toml:13: agent hub has no kind"},
		{"[agents]\nbuilder = { kind = \"b\", repo = \"acme/x\", worktree = \"y\" }\n", "agent builder is declared twice"},
		{"[agents]\n\nweb = { kind = \"b\", reports_to = \"nobody\", repo = \"acme/x\" }\n", "reports to nobody"},
		{"[agents]\nhub = { kind = \"b\", repo = \"acme/x\", denny = [\"x\"] }\n", "skein.toml:13: agents.hub.denny is not a key skein knows (expected a key of [agents.hub])"},
		{"[agents]\nhub = { kind = \"b\", repo = \"acme/x\" }\ncapp = 3\n", "skein.toml:14: agents.capp is not an agent's line: [agents] holds one per agent, such as builder = { kind = \"builder\", repo = \"owner/name\" }, and a key written below [agents] lands in it. Move capp above [agents]. Did you mean cap?"},
	} {
		if _, err := rostertree.ParseRoster("skein.toml", []byte(base+builder+"\n"+c.toml)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: got %v, want %q", c.toml, err, c.want)
		}
	}
}

// B-495. A roster that is not there is a NoRosterError that says where it
// looked, and still reads as a missing file.
func TestAMissingRosterSaysWhatIsMissing(t *testing.T) {
	_, err := rostertree.LoadRoster(paths.Dirs{}, filepath.Join(t.TempDir(), "nope.toml"))
	var nr *rostertree.NoRosterError
	if !errors.As(err, &nr) || !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "nope.toml does not exist") {
		t.Errorf("%v", err)
	}
	if _, err := rostertree.LoadRoster(paths.Dirs{}, formation.FileName); err == nil || !strings.HasPrefix(err.Error(), "no skein.toml in ") {
		t.Errorf("%v", err)
	}
}

// A roster that sets no held_note_ttl holds a note for 12h, one that sets it
// holds it that long, and "never" holds it for good.
func TestHeldNoteTTLDefaultsToTwelveHours(t *testing.T) {
	for _, c := range []struct {
		ttl   string
		want  time.Duration
		limit bool
	}{{"", 12 * time.Hour, true}, {"90m", 90 * time.Minute, true}, {"never", 0, false}} {
		src := base + builder
		if c.ttl != "" {
			src = base + "held_note_ttl = \"" + c.ttl + "\"\n" + builder
		}
		f, err := rostertree.ParseRoster("skein.toml", []byte(src))
		if err != nil {
			t.Fatalf("%q: %v", c.ttl, err)
		}
		if got, ok := f.HeldNoteLimit(); got != c.want || ok != c.limit {
			t.Errorf("held_note_ttl %q: %v, %v, want %v, %v", c.ttl, got, ok, c.want, c.limit)
		}
	}
}

// A roster that leaves trust_folders out has each start trust its folders,
// skein's default, read from the one place that defines it; false turns the
// writes off, and a value that is not true or false is refused by check.
//
// What it costs when this fails: an unattended start sits at a trust dialog,
// or a roster that turned the writes off has them made anyway.
func TestTrustFoldersDefaultsToOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line string
		want bool
	}{{"", formation.DefaultTrustFolders}, {"trust_folders = false\n", false}, {"trust_folders = true\n", true}} {
		f, err := rostertree.ParseRoster("skein.toml", []byte(base+c.line+builder))
		if err != nil {
			t.Fatalf("%q: %v", c.line, err)
		}
		if f.Trusts() != c.want {
			t.Errorf("%q: trusts %v, want %v", c.line, f.Trusts(), c.want)
		}
	}
	if !formation.DefaultTrustFolders {
		t.Error("skein's default is to trust the folders it hands the runtime")
	}
	if _, err := rostertree.ParseRoster("skein.toml", []byte(base+"trust_folders = \"yes\"\n"+builder)); err == nil || !strings.Contains(err.Error(), "trust_folders") {
		t.Errorf("a trust_folders that is not a bool: %v", err)
	}
}

// G-601, B-651: a roster that sets no [talk] window holds an agent the
// operator focuses on for 30m by default, one that sets it holds that long,
// "never" turns focus off, and a value that is not a time, or is past the
// longest focus, 8h, is refused.
func TestTalkWindowDefaultsToThirtyMinutes(t *testing.T) {
	for _, c := range []struct {
		window string
		want   time.Duration
		on     bool
	}{{"", 30 * time.Minute, true}, {"45m", 45 * time.Minute, true}, {"never", 0, false}} {
		src := base + builder
		if c.window != "" {
			src = base + "[talk]\nwindow = \"" + c.window + "\"\n" + builder
		}
		f, err := rostertree.ParseRoster("skein.toml", []byte(src))
		if err != nil {
			t.Fatalf("%q: %v", c.window, err)
		}
		if got, ok := f.TalkWindow(); got != c.want || ok != c.on {
			t.Errorf("[talk] window %q: %v, %v, want %v, %v", c.window, got, ok, c.want, c.on)
		}
	}
	if _, err := rostertree.ParseRoster("skein.toml", []byte(base+"[talk]\nwindow = \"soon\"\n"+builder)); err == nil || !strings.Contains(err.Error(), "[talk] window") {
		t.Errorf("a window of \"soon\": %v", err)
	}
	if _, err := rostertree.ParseRoster("skein.toml", []byte(base+"[talk]\nwindow = \"9h\"\n"+builder)); err == nil || !strings.Contains(err.Error(), "[talk] window \"9h\" is over the longest focus, 8h") {
		t.Errorf("a window of 9h: %v", err)
	}
	if _, err := rostertree.ParseRoster("skein.toml", []byte(base+"[talk]\nwindow = \"8h\"\n"+builder)); err != nil {
		t.Errorf("a window of 8h: %v", err)
	}
}

// B-603: a roster that sets no standdown_unread_after lets a park go ahead of
// an unread stand-down after 10m; "never" keeps the block; a bad value is refused.
func TestStandDownUnreadAfterDefaultsToTenMinutes(t *testing.T) {
	for _, c := range []struct {
		v    string
		want time.Duration
		on   bool
	}{{"", 10 * time.Minute, true}, {"2m", 2 * time.Minute, true}, {"never", 0, false}} {
		src := base + builder
		if c.v != "" {
			src = base + "standdown_unread_after = \"" + c.v + "\"\n" + builder
		}
		f, err := rostertree.ParseRoster("skein.toml", []byte(src))
		if err != nil {
			t.Fatalf("%q: %v", c.v, err)
		}
		if got, ok := f.StandDownUnreadLimit(); got != c.want || ok != c.on {
			t.Errorf("%q: %v, %v", c.v, got, ok)
		}
	}
	if _, err := rostertree.ParseRoster("skein.toml", []byte(base+"standdown_unread_after = \"soon\"\n"+builder)); err == nil {
		t.Error("a window of soon was accepted")
	}
}

// B-705: a command names the roster by the file it read, so words about a
// roster named by --file or SKEIN_FILE never say skein.toml of another file.
//
// What it costs when this fails: "would add helper to skein.toml" while the
// plan writes other.toml, and a person opens the wrong file to check it.
func TestARosterIsNamedByItsFile(t *testing.T) {
	for path, want := range map[string]string{"": formation.FileName, "skein.toml": formation.FileName, "other.toml": "other.toml",
		"../fleet/other.toml": "other.toml", "/srv/acme/skein.toml": formation.FileName} {
		if got := formation.Named(path); got != want {
			t.Errorf("Named(%q) = %q, want %q", path, got, want)
		}
	}
	f, err := rostertree.ParseRoster("rosters/other.toml", acme(t))
	if err != nil {
		t.Fatal(err)
	}
	if f.Name() != "other.toml" {
		t.Errorf("a roster read from rosters/other.toml is named %q", f.Name())
	}
}

// acme is the made-up project's roster, the fixtures' acme (ruling 83).
func acme(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(fixtures.Roster("acme"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
