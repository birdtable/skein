package rostertree

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

const top = "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"
const hubOnly = "\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"

// [states], [rules.irreversible], [gate] and [runs] are checked as the gate and the brief will
// read them: a table without [phase], an ask or a tell in an attended
// state, an ask for no agent, a tell of no notice kind, a gate key that moved, a repo that is not
// owner/name, and a run log folder outside the repo each fail.
func TestPhasesGateAndRunsAreChecked(t *testing.T) {
	t.Parallel()
	ok := top + "[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\nmax_age = \"5m\"\n" +
		"[states.night]\nroles = [\"*\"]\nrepos = [\"*\"]\nunattended = true\nask = [\"hub\", \"lead\"]\ntell = [\"ask\"]\n" +
		"[rules.irreversible]\ntags = [\"bash:git push *\"]\nallow_paths = [\"docs/**\"]\n[runs]\nrepo = \"acme/hq\"\n" + hubOnly
	f, err := ParseRoster("skein.toml", []byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Phases["night"].Tell; len(got) != 1 || got[0] != domainroster.NoticeAsk {
		t.Errorf("[states.night] tell: %q", got)
	}
	if f.Phase.Age().Minutes() != 5 || f.Runs.Folder() != domainroster.DefaultRunsDir || (domainroster.Runs{Dir: "/logs/"}).Folder() != "logs" || (domainroster.Phase{}).Age() != domainroster.DefaultMaxAge {
		t.Error("defaults")
	}
	dirs := paths.Dirs{Home: "/u", Data: "/u/.local/share/skein"}
	if d, err := f.CloneDir(dirs, "acme/hq"); err != nil || d != filepath.FromSlash("/u/.local/share/skein/acme/repos/acme/hq") {
		t.Errorf("%s %v", d, err)
	}
	for _, bad := range []string{"fleet", "a/b/c", "../x", "/x"} {
		if _, err := f.CloneDir(dirs, bad); err == nil {
			t.Errorf("CloneDir(%q)", bad)
		}
	}
	// A repo machine.toml's [clones] names is the person's own clone
	f.Clones = map[string]string{"acme/hq": "~/code/hq"}
	if d, err := f.CloneDir(dirs, "acme/hq"); err != nil || d != filepath.FromSlash("/u/code/hq") {
		t.Errorf("[clones]: %s %v", d, err)
	}
	if d, err := f.CloneDir(dirs, "acme/shop"); err != nil || !strings.HasSuffix(d, filepath.FromSlash("/repos/acme/shop")) {
		t.Errorf("a repo [clones] does not name: %s %v", d, err)
	}
	for name, c := range map[string]struct{ toml, says string }{
		"states with no phase":    {top + "[states.x]\nroles = []\n" + hubOnly, "no [phase]"},
		"gate with no phase":      {top + "[gate]\nland_requires = \"verdict\"\n" + hubOnly, "[gate] holds pushes"},
		"ask for nobody":          {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.x]\nunattended = true\nask = [\"nobody\"]\n" + hubOnly, "is no agent"},
		"ask while attended":      {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.x]\nask = [\"hub\"]\n" + hubOnly, "is not unattended"},
		"tell while attended":     {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.x]\ntell = [\"ask\"]\n" + hubOnly, "tell lists what a person is still sent in an unattended state, and the state is not unattended"},
		"tell unknown kind":       {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.x]\nunattended = true\ntell = [\"stall\"]\n" + hubOnly, `tell holds "stall", which is no notice kind: one of info, ask, approval`},
		"ask_mode unknown":        {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.x]\nunattended = true\nask_mode = \"wait\"\n" + hubOnly, `ask_mode is "wait": one of record, block`},
		"ask_mode while attended": {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.x]\nask_mode = \"block\"\n" + hubOnly, "ask_mode says what a question to a person does in an unattended state, and the state is not unattended"},
		"repo not owner/name":     {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.x]\nrepos = [\"shop\"]\n" + hubOnly, "not owner/name or *"},
		"gate commands moved":     {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[gate]\ncommands = [\"Bash(git push *)\"]\n" + hubOnly, "write it as [rules.irreversible] tags"},
		"land_requires unknown":   {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[gate]\nland_requires = \"review\"\n" + hubOnly, "land_requires"},
		"gate paths moved":        {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[gate]\nallow_paths = [\"docs/**\"]\n" + hubOnly, "write it as [rules.irreversible] allow_paths"},
		"runs repo":               {top + "[runs]\nrepo = \"fleet\"\n" + hubOnly, "[runs] repo"},
		"runs dir":                {top + "[runs]\nrepo = \"a/b\"\ndir = \"../x\"\n" + hubOnly, "[runs] dir"},
		"runs tiers, no key":      {top + "[runs]\nrepo = \"a/b\"\ntiers = [\"go\", \"Race 1\"]\n" + hubOnly, `[runs] tiers: "Race 1" is not a tier's key`},
		"runs tiers, no word":     {top + "[runs]\nrepo = \"a/b\"\ntiers = [\"vuln=\"]\n" + hubOnly, `[runs] tiers: "vuln=" is not a tier's key`},
		"runs tiers, a fact":      {top + "[runs]\nrepo = \"a/b\"\ntiers = [\"bin\"]\n" + hubOnly, "[runs] tiers: bin is a fact of the train's line and no tier"},
		"runs tiers, twice":       {top + "[runs]\nrepo = \"a/b\"\ntiers = [\"vuln\", \"vuln=reused\"]\n" + hubOnly, "[runs] tiers: vuln is listed twice"},
		"irreversible no phase":   {top + "[rules.irreversible]\ntags = [\"bash:git push*\"]\n" + hubOnly, "[rules.irreversible] holds pushes"},
		"tag with no prefix":      {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[rules.irreversible]\ntags = [\"git push\"]\n" + hubOnly, "none of the prefixes"},
		"tag the gate can't see":  {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[rules.irreversible]\ntags = [\"tool:Write\"]\n" + hubOnly, "only bash: tags"},
		"irreversible path":       {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[rules.irreversible]\nallow_paths = [\"/etc/**\"]\n" + hubOnly, "not a path pattern"},
		"max_age":                 {top + "[phase]\nrepo = \"a/b\"\nfile = \"p\"\nmax_age = \"never\"\n" + hubOnly, "max_age"},
	} {
		_, err := ParseRoster("skein.toml", []byte(c.toml))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !domainroster.Allows([]string{"*"}, "x") || domainroster.Allows(nil, "x") || !domainroster.Allows([]string{"a"}, "a") || domainroster.Allows([]string{"a"}, "") {
		t.Error("Allows")
	}
	// GatePattern and MatchPath are the gate's, and their cases with them
	// (domain/gate's TestAGateRuleIsItsPatternAndAPathItsGlob); one
	// of each holds that the roster's forwards answer as the gate does.
	if p, ok := domainroster.GatePattern(" Bash(make deploy *) "); !ok || p != "make deploy *" || !domainroster.MatchPath("docs/**", "docs/runs/a.md") || domainroster.MatchPath("docs/**", "src/docs/a") {
		t.Errorf("the roster's forwards: %q %v", p, ok)
	}
}

// twoTeams is a project whose teams keep their run logs in their leads'
// repos, and whose [runs] is the fleet's.
const twoTeams = top + "[runs]\nrepo = \"acme/hq\"\n" +
	"[teams.shop]\nshare = 0.5\nlead = \"shop-lead\"\nruns = { repo = \"acme/shop\" }\n" +
	"[teams.web]\nshare = 0.5\nruns = { repo = \"acme/web\", dir = \"logs\" }\n" +
	"[teams.ops]\nshare = 0.2\nruns = { repo = \"acme/hq\" }\n" +
	"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n" +
	"shop-lead = { kind = \"lead\", team = \"shop\", reports_to = \"hub\", repo = \"acme/shop\" }\n" +
	"builder-2 = { kind = \"builder\", team = \"shop\", reports_to = \"shop-lead\", repo = \"acme/shop\" }\n" +
	"web-builder = { kind = \"builder\", team = \"web\", reports_to = \"hub\", repo = \"acme/web\" }\n"

// A team's runs are where its agents' run logs are, and every other agent
// reads the project's [runs]; RunLogs is each place once, a team that names
// the project's place counted with it.
//
// What it costs when this fails: a fleet that keeps one run log per team,
// each in its lead's repo, briefs every agent with no NOW line, and the
// morning report reads no verdict.
func TestATeamsRunLogsAreItsOwn(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(twoTeams))
	if err != nil {
		t.Fatal(err)
	}
	for team, want := range map[string]string{"shop": "acme/shop:docs/runs [teams.shop] runs", "web": "acme/web:logs [teams.web] runs", "": "acme/hq:docs/runs [runs]", "core": "acme/hq:docs/runs [runs]"} {
		r, at, ok := f.RunsFor(team)
		if got := r.Repo + ":" + r.Folder() + " " + at; !ok || got != want {
			t.Errorf("team %q: %s, want %s", team, got, want)
		}
	}
	var got []string
	for _, l := range f.RunLogs() {
		got = append(got, fmt.Sprintf("%s:%s %v %v", l.Repo, l.Folder(), l.Project, l.Teams))
	}
	if want := "acme/hq:docs/runs true [ops] | acme/shop:docs/runs false [shop] | acme/web:logs false [web]"; strings.Join(got, " | ") != want {
		t.Errorf("RunLogs:\n%s\nwant\n%s", strings.Join(got, " | "), want)
	}
	none, err := ParseRoster("skein.toml", []byte(top+hubOnly))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := none.RunsFor(""); ok || len(none.RunLogs()) != 0 {
		t.Error("a project with no runs anywhere has run logs")
	}
}

// [runs] tiers are the tiers a train line owes, as written, and a roster
// that names none, or has no [runs], owes none.
//
// What it costs when this fails: a project's tiers are not asked of its train
// lines, and a tree lands with one never run.
func TestTheProjectsTiersAreRead(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"[runs]\nrepo = \"acme/hq\"\ntiers = [\"unit\", \"smoke-web\", \"vuln=reused\"]\n": "unit smoke-web vuln=reused",
		"[runs]\nrepo = \"acme/hq\"\n": "",
		"":                             "",
	} {
		f, err := ParseRoster("skein.toml", []byte(top+body+hubOnly))
		if err != nil {
			t.Errorf("%q: %v", body, err)
			continue
		}
		if got := strings.Join(f.ProofTiers(), " "); got != want {
			t.Errorf("%q: tiers %q, want %q", body, got, want)
		}
	}
}

// check refuses a team's runs that the readers can't place: a repo that is
// not owner/name, a folder outside the repo, and the [teams.<team>.runs]
// table, which remove would leave behind; and a team's tiers, which nothing reads.
func TestCheckRefusesABadTeamRuns(t *testing.T) {
	t.Parallel()
	shop := top + "[teams.shop]\nshare = 0.5\n"
	member := "\n[agents]\nhub = { kind = \"lead\", team = \"shop\", repo = \"acme/hq\" }\n"
	for name, c := range map[string]struct{ toml, says string }{
		"repo not owner/name": {shop + "runs = { repo = \"shop\" }\n" + member, "team shop: runs repo \"shop\" is not owner/name"},
		"repo with ..":        {shop + "runs = { repo = \"acme/..\" }\n" + member, "is not owner/name"},
		"no repo":             {shop + "runs = { dir = \"logs\" }\n" + member, "is not owner/name"},
		"dir with ..":         {shop + "runs = { repo = \"acme/shop\", dir = \"docs/../../x\" }\n" + member, "team shop: runs dir \"docs/../../x\" is not a folder inside the repo"},
		"dir absolute":        {shop + "runs = { repo = \"acme/shop\", dir = \"/var/runs\" }\n" + member, "is not a folder inside the repo"},
		"tiers":               {shop + "runs = { repo = \"acme/shop\", tiers = [\"go\"] }\n" + member, "team shop: runs tiers is not read"},
		"a sub-table":         {shop + "[teams.shop.runs]\nrepo = \"acme/shop\"\n" + member, "write its run logs in [teams.shop] as runs = { repo = \"acme/shop\", dir = \"docs/runs\" }"},
	} {
		_, err := ParseRoster("skein.toml", []byte(c.toml))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := ParseRoster("skein.toml", []byte(shop+"runs = { repo = \"acme/shop\", dir = \"docs/runs/\" }\n"+member)); err != nil {
		t.Errorf("a good team runs: %v", err)
	}
}

// A [phases.<name>] that sets roles, repos, unattended or ask is refused at
// its own line, naming the [states.<name>] they moved to, and none of its
// rules is read; one beside a [states.<name>] is refused too, at the old
// table's line. A [phases.<name>] holding only rollout is read as before.
//
// What it costs when this fails: a roster that still writes [phases] gates
// by rules nobody reads any more, or by two tables at once with one quietly
// winning.
func TestAMovedPhasesTableIsRefused(t *testing.T) {
	t.Parallel()
	head := top + "[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n"
	for name, c := range map[string]struct{ toml, says string }{
		"phases alone": {head + "[phases.build]\nroles = [\"*\"]\nunattended = true\n" + hubOnly,
			"skein.toml:8: [phases.build] is now [states.build]: write roles, unattended under [states.build], which is where they are read"},
		"inline": {head + "[phases]\nbuild = { repos = [\"*\"] }\n" + hubOnly,
			"skein.toml:9: [phases.build] is now [states.build]"},
		"both": {head + "[states.build]\nroles = [\"*\"]\n\n[phases.build]\nroles = [\"lead\"]\n" + hubOnly,
			"skein.toml:11: [phases.build] is now [states.build], and [states.build] is set too: move roles into it and delete them here"},
	} {
		f, err := ParseRoster("skein.toml", []byte(c.toml))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
		if f != nil {
			t.Errorf("%s: a roster was read", name)
		}
	}
	_, err := ParseRoster("skein.toml", []byte(head+"[states.build]\nroles = [\"lead\"]\n\n[phases.build]\nrollout = false\n"+hubOnly))
	if err == nil || !strings.Contains(err.Error(), "skein.toml:12: phases.<name>.rollout was removed in v0.4.0") {
		t.Errorf("[states.build] with a rollout in [phases.build]: %v, want it refused as removed", err)
	}
}

// A state's ask_mode is folded into its phase's rules as its other keys
// are, and an agent's own ask mode wins over it, record when neither says.
//
// What it costs when this fails: a roster that wrote block has its hub's
// questions recorded anyway, or one agent's block makes the whole night
// wait.
func TestAnAgentsAskModeWinsOverItsStates(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(top+"[phase]\nrepo = \"a/b\"\nfile = \"p\"\n[states.night]\nunattended = true\nask = [\"hub\"]\nask_mode = \"block\"\n"+hubOnly))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Phases["night"].AskMode; got != domainroster.AskBlock {
		t.Errorf("the night's ask mode is %q, want block", got)
	}
	for _, c := range []struct{ state, own, want string }{
		{"", "", domainroster.AskRecord}, {domainroster.AskBlock, "", domainroster.AskBlock}, {domainroster.AskBlock, domainroster.AskRecord, domainroster.AskRecord}, {"", domainroster.AskBlock, domainroster.AskBlock},
	} {
		if got := domainroster.AskModeOf(c.state, c.own); got != c.want {
			t.Errorf("AskModeOf(%q, %q) = %q, want %q", c.state, c.own, got, c.want)
		}
	}
}
