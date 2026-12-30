package rostertree

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster" // roster is a const here
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// tree writes files into a fresh roster repo and loads it. The key
// "machine.toml" (and "machine.md") goes to a machine folder of its own, as
// the XDG config dir would hold it.
func tree(t *testing.T, files map[string]string) (*domainroster.Tree, error) {
	t.Helper()
	root := isolate.TempDir(t)
	repo, mach := filepath.Join(root, "roster"), filepath.Join(root, "xdg", "skein")
	for name, body := range files {
		dir := repo
		if strings.HasPrefix(name, "machine.") {
			dir = mach
		}
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Load(Paths{Roster: filepath.Join(repo, "skein.toml"), Machine: filepath.Join(mach, "machine.toml")})
}

func mustTree(t *testing.T, files map[string]string) *domainroster.Tree {
	t.Helper()
	tr, err := tree(t, files)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// acme is the example tree, the shared fixtures'.
func acme(t *testing.T) *domainroster.Tree {
	t.Helper()
	tr, err := Load(Paths{Roster: fixtures.Roster("acme"), Machine: fixtures.Machine()})
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

const roster = `fleet    = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 4

[agents]
hub       = { kind = "orchestrator", repo = "acme/hq" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
builder-3 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
`

func resolve(t *testing.T, tr *domainroster.Tree, name string) domainroster.Effective {
	t.Helper()
	e, err := tr.Resolve(name)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// keyLines is how many lines of src are neither blank nor a comment.
func keyLines(src []byte) int {
	n := 0
	for line := range strings.Lines(string(src)) {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			n++
		}
	}
	return n
}

// The example tree is what 004 shows: every file short, nothing check warns
// about, and each agent's values from the level 004 says.
//
// What it costs when this fails: the example a person copies is crowded, or
// a value comes from somewhere the docs don't say.
func TestTheAcmeTreeIsShortAndQuiet(t *testing.T) {
	t.Parallel()
	tr := acme(t)
	files := []string{fixtures.Machine()}
	for _, in := range []string{"*.toml", "*/*.toml"} {
		found, _ := filepath.Glob(filepath.Join(fixtures.Project("acme"), in))
		files = append(files, found...)
	}
	if len(files) < 7 {
		t.Fatalf("the example is %v: want the machine's, the project's, each kind's and an agent's", files)
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		most := 25
		if filepath.Base(p) == "skein.toml" {
			most = 40 // it has the fleet's phases, rules and run logs too
		}
		if n := keyLines(b); n > most {
			t.Errorf("%s holds %d lines of keys: the example is meant to be a handful", p, n)
		}
	}
	if w := slices.DeleteFunc(tr.Warnings(), func(w domainroster.Warning) bool { return w.Inert }); len(w) > 0 { // an inert key is named until its release
		t.Errorf("the example warns: %v", w)
	}
	web := resolve(t, tr, "web-builder")
	if web.Model != "sonnet" || web.Context != 400_000 || !slices.Equal(web.MCP, []string{"browser"}) || web.Effort != "medium" {
		t.Errorf("web-builder: %+v", web)
	}
	if got := web.Sources["context"][0].String(); got != "agents/web-builder.toml:3" {
		t.Errorf("web-builder's context came from %s", got)
	}
	if n := len(web.Instructions); n != 4 || web.Instructions[0].Level != "machine" || web.Instructions[3].Level != "agent" {
		t.Errorf("instructions, general first: %+v", web.Instructions)
	}
	rev := resolve(t, tr, "reviewer")
	if rev.Agent != "" || rev.Limits.KindMax != 2 || rev.Limits.Cap != 8 {
		t.Errorf("an instance of reviewer: %+v", rev)
	}
}

// An unknown key in the security class is an error with its file, its line
// and the nearest name (TestAnUnknownKeyIsAWarningOutsideTheSecurityClass
// holds the rest); a key set at a level that may not set it is an error
// naming the file it belongs in.
//
// What it costs when this fails: a typo such as moddel = "opus" is dropped
// in silence and the agent runs on another model, or a person can't tell
// where a value is supposed to go.
func TestEveryUnknownOrMisplacedKeyIsRefused(t *testing.T) {
	t.Parallel()
	base := map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"}
	cases := []struct {
		file, body, want string
	}{
		{"kinds/builder.toml", "denny = [\"Bash(rm*)\"]\n", "kinds/builder.toml:1: denny is not a key skein knows (expected a key of a kind's file). Did you mean deny?"},
		{"skein.toml", roster + "[defaults]\nalow = [\"Bash(go*)\"]\n", "skein.toml:11: alow is not a key skein knows (expected a key of [defaults]). Did you mean allow?"},
		{"kinds/builder.toml", "[runtime.claude]\nsandbox_mod = \"x\"\n", "kinds/builder.toml:2: sandbox_mod is not a key of [runtime.claude]"},
		{"machine.toml", "[defaults]\nmcp_dney = [\"x\"]\n", "machine.toml:2: mcp_dney is not a key skein knows (expected a key of [defaults]). Did you mean mcp_deny?"},
		{"machine.toml", "[defaults]\nmodel = \"opus\"\n", "machine.toml:2: model is not this machine's to set: machine.toml holds limits and denies. Set it in skein.toml [defaults] or kinds/<kind>.toml"},
		{"agents/builder-2.toml", "max = 3\n", "agents/builder-2.toml:1: max is a kind's: set it in kinds/builder.toml"},
		{"agents/builder-2.toml", "reports_to = \"hub\"\n", "agents/builder-2.toml:1: reports_to is the roster's: set it on builder-2 in skein.toml [agents]"},
		{"agents/builder-2.toml", "summary = \"x\"\n", "summary is the roster's"},
		{"kinds/builder.toml", "effort = \"huge\"\n", `kinds/builder.toml:1: effort "huge" is not one of low, medium, high, xhigh, max`},
		{"kinds/builder.toml", "account_dialog = \"ask\"\n", `kinds/builder.toml:1: account_dialog "ask" is not one of fresh, resume, report`},
		{"agents/builder-2.toml", "ask_mode = \"wait\"\n", `agents/builder-2.toml:1: ask_mode "wait" is not one of record, block`},
		{"kinds/builder.toml", "context = 50_000\n", "context 50000 is outside 100000 to 1000000"},
		{"kinds/builder.toml", "effort = 3\n", "kinds/builder.toml:1: effort is an integer here, a string was expected (one of low, medium, high, xhigh, max)"},
		{"kinds/builder.toml", "context = 9_000_000_000\n", "context is an integer 9000000000 here, an integer from -2147483648 to 2147483647 was expected"},
		{"kinds/builder.toml", "mcp = [\"a\", 2]\n", "mcp holds an integer, a list of strings was expected"},
		{"kinds/builder.toml", "context = \"big\"\n", "kinds/builder.toml:1: context is a string here, an integer was expected"},
		{"kinds/builder.toml", "mcp = \"github\"\n", "kinds/builder.toml:1: mcp is a string here, a list of strings was expected"},
		{"kinds/builder.toml", "[runtime.claude]\nremote_control = \"yes\"\n", "kinds/builder.toml:2: remote_control is a string here, a boolean was expected (true or false)"},
		{"kinds/builder.toml", "idle_timeout = \"soon\"\n", `idle_timeout "soon" is not a time`},
		{"kinds/builder.toml", "account = \"sam@example.com\"\n", "never a path or an email"},
		{"kinds/builder.toml", "summary = \"" + strings.Repeat("x", 201) + "\"\n", "summary is 201 characters"},
		{"kinds/builder.toml", "model = \n", "kinds/builder.toml:1:"},
		{"agents/buidler-2.toml", "", "agents/buidler-2.toml: buidler-2 is not an agent in skein.toml. Did you mean builder-2?"},
		{"kinds/Big.toml", "", `"Big" is not a kind's name`},
		{"skein.toml", strings.Replace(roster, `kind = "builder", reports_to = "hub", repo = "acme/shop" }`, `kind = "bilder", reports_to = "hub", repo = "acme/shop" }`, 1), "skein.toml:8: agent builder-2 is of kind bilder, and there is no kinds/bilder.toml or .md. Did you mean builder?"},
		{"skein.toml", roster + "\n[[kind]]\nname = \"builder\"\nmax = 1\n", "skein.toml:11: [[kind]] builder: a kind goes in kinds/builder.toml, its card in kinds/builder.md"},
		{"machine.toml", "[memory]\npressure = \"high\"\n", `memory.pressure "high" is not one of normal, warn, critical`},
		{"machine.toml", "[jobs.heavy-test]\nslots = 0\ncommands = [\"Bash(npm test*)\"]\n", "jobs.heavy-test: slots is 0"},
	}
	for _, c := range cases {
		files := map[string]string{}
		maps.Copy(files, base)
		files[c.file] = c.body
		_, err := tree(t, files)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s with %q: got %v, want %q", c.file, c.body, err, c.want)
		}
	}
}

// An unknown key outside the security class is a warning with its file,
// its line and the nearest name, and the tree loads past it: a settings
// file's, a [runtime.<name>] block's, the roster's own and machine.toml's
// . A file written for a newer skein still reads in this one.
func TestAnUnknownKeyIsAWarningOutsideTheSecurityClass(t *testing.T) {
	t.Parallel()
	base := map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"}
	for _, c := range []struct{ file, body, want string }{
		{"kinds/builder.toml", "moddel = \"opus\"\n", "kinds/builder.toml:1: moddel is not a key skein knows (expected a key of a kind's file). Did you mean model?"},
		{"agents/builder-2.toml", "\ncontxt = 200_000\n", "agents/builder-2.toml:2: contxt is not a key skein knows (expected a key of an agent's file). Did you mean context?"},
		{"skein.toml", roster + "[defaults]\nmoddel = \"opus\"\n", "skein.toml:11: moddel is not a key skein knows (expected a key of [defaults]). Did you mean model?"},
		{"kinds/builder.toml", "[runtime.claude]\nremote_contrl = true\n", "kinds/builder.toml:2: remote_contrl is not a key of [runtime.claude]. Did you mean remote_control?"},
		{"skein.toml", "capp = 3\n" + roster, "skein.toml:1: capp is not a key skein knows (expected a top-level key). Did you mean cap?"},
		{"machine.toml", "[disk]\nfree = \"9G\"\n", "machine.toml:2: disk.free is not a key skein knows (expected a key of [disk])"},
	} {
		files := map[string]string{c.file: c.body}
		for k, v := range base {
			if k != c.file {
				files[k] = v
			}
		}
		tr, err := tree(t, files)
		if err != nil {
			t.Errorf("%s with %q: refused: %v", c.file, c.body, err)
			continue
		}
		var got []string
		for _, w := range tr.Warnings() {
			got = append(got, w.String())
		}
		if !slices.Contains(got, c.want) {
			t.Errorf("%s with %q: warned %q, want %q", c.file, c.body, got, c.want)
		}
	}
}

// An agent's settings have one home, agents/<name>.toml: an [[agent]] block
// that still holds one is refused, naming the file it goes in, rather than
// read as it was before v0.4.0.
func TestAnAgentBlockHoldsNoSetting(t *testing.T) {
	t.Parallel()
	_, err := tree(t, map[string]string{
		"skein.toml": "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[[agent]]\nname = \"hub\"\nrole = \"hub\"\nrepo = \"acme/hq\"\nworktree = \"hub\"\nmodel = \"opus\"\n",
	})
	if err == nil || !strings.Contains(err.Error(), "skein.toml:11: model in agent hub's [[agent]] block: an agent's settings go in agents/hub.toml") {
		t.Errorf("got %v", err)
	}
}

// A name that is neither an agent nor a kind is refused with the nearest.
func TestResolveRefusesAnUnknownName(t *testing.T) {
	t.Parallel()
	_, err := acme(t).Resolve("web-bulder")
	if !errors.Is(err, domainroster.ErrNoAgent) || !strings.Contains(err.Error(), "Did you mean web-builder?") {
		t.Errorf("got %v", err)
	}
}

// bypassPermissions is a mode a project may choose: check takes it at a
// kind and an agent, and the
// agent's effective config carries it; a mode Claude has no name for is
// still refused.
//
// What it costs when this fails: the mode a person chose is refused at
// check, or reaches the launch line as something else.
func TestCheckTakesBypassPermissions(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n",
		"kinds/builder.toml": "[runtime.claude]\npermission_mode = \"bypassPermissions\"\n", "agents/builder-3.toml": "[runtime.claude]\npermission_mode = \"bypassPermissions\"\n"})
	for _, name := range []string{"builder-2", "builder-3"} {
		if e := resolve(t, tr, name); e.Mode != "bypassPermissions" {
			t.Errorf("%s runs in %q", name, e.Mode)
		}
	}
	_, err := tree(t, map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": "[runtime.claude]\npermission_mode = \"yolo\"\n"})
	if err == nil || !strings.Contains(err.Error(), `permission_mode "yolo" is not one of default, manual, acceptEdits, plan, dontAsk, auto, bypassPermissions`) {
		t.Errorf("an unknown mode: %v", err)
	}
}

// start was the roster's alone, so a kind of agents that wait for work had
// every one of them say so on its own [agents] line. A kind's file or an
// agent's own sets it now, the roster's line wins over a kind's, and the
// roster's and the agent file's both is refused.
//
// What it costs when this fails: plan starts a kind's agents that were
// meant to wait for skein agent start or a note, or the start a person set in a
// kind file is not the one plan reads.
func TestStartIsAKindsOrAnAgentsOwn(t *testing.T) {
	t.Parallel()
	base := map[string]string{
		"skein.toml":            roster + "builder-4 = { kind = \"builder\", reports_to = \"hub\", repo = \"acme/shop\", start = \"auto\" }\n",
		"kinds/builder.toml":    "start = \"on-demand\"\n",
		"kinds/orchestrator.md": "x\n",
		"agents/builder-3.toml": "start = \"auto\"\n",
	}
	tr := mustTree(t, base)
	for name, want := range map[string]bool{"hub": false, "builder-2": true, "builder-3": false, "builder-4": false} {
		a, _ := tr.Formation.Agent(name)
		if a.OnDemand() != want {
			t.Errorf("%s on demand %v, want %v (start %q)", name, a.OnDemand(), want, a.Start)
		}
	}
	e := resolve(t, tr, "builder-2")
	if e.Start != "on-demand" || len(e.Sources["start"]) == 0 || e.Sources["start"][0].File != path.Join("kinds", "builder.toml") {
		t.Errorf("builder-2's start is %q from %v, want on-demand from kinds/builder.toml", e.Start, e.Sources["start"])
	}
	if e := resolve(t, tr, "builder-4"); e.Start != "auto" || e.Sources["start"][0].File != "skein.toml" {
		t.Errorf("builder-4's start is %q from %v, want auto from skein.toml", e.Start, e.Sources["start"])
	}
	// start says what plan does, not how the session runs: it moves no hash
	auto := mustTree(t, map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"})
	if got, was := resolve(t, tr, "builder-2").Hash, resolve(t, auto, "builder-2").Hash; got != was {
		t.Errorf("start changed builder-2's hash from %s to %s", was, got)
	}

	both := map[string]string{"skein.toml": base["skein.toml"], "kinds/orchestrator.md": "x\n", "agents/builder-4.toml": "start = \"on-demand\"\n"}
	if _, err := tree(t, both); err == nil || !strings.Contains(err.Error(), "start is set for builder-4 in skein.toml") {
		t.Errorf("the roster's start and the agent file's both: %v", err)
	}
	if _, err := tree(t, map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": "start = \"later\"\n"}); err == nil || !strings.Contains(err.Error(), `"later" is not one of auto, on-demand`) {
		t.Errorf("a start that is neither: %v", err)
	}
}

// chrome is a kind's or an agent's, said by config show with where it came
// from, and in the hash, since it changes how the session runs; unset is
// Claude's own, and moves no hash.
//
// What it costs when this fails: a designer's browser is not passed, or a
// change to it shows no drift and the running session keeps the old one.
func TestChromeIsAKindsSettingInTheHash(t *testing.T) {
	t.Parallel()
	files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": "[runtime.claude]\nchrome = true\n", "agents/builder-3.toml": "[runtime.claude]\nchrome = false\n"}
	tr := mustTree(t, files)
	plain := mustTree(t, map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": ""})
	e2, e3, hub := resolve(t, tr, "builder-2"), resolve(t, tr, "builder-3"), resolve(t, tr, "hub")
	if e2.Chrome == nil || !*e2.Chrome || e2.Sources["chrome"][0].File != path.Join("kinds", "builder.toml") {
		t.Errorf("builder-2's chrome: %v from %v", e2.Chrome, e2.Sources["chrome"])
	}
	if e3.Chrome == nil || *e3.Chrome {
		t.Errorf("builder-3's own false: %v", e3.Chrome)
	}
	if hub.Chrome != nil || hub.Hash != resolve(t, plain, "hub").Hash {
		t.Errorf("hub's chrome is unset, and its hash unmoved: %v", hub.Chrome)
	}
	if e2.Hash == resolve(t, plain, "builder-2").Hash {
		t.Error("chrome = true left builder-2's hash as it was")
	}
	var shown []string
	for _, f := range domainroster.Fields(e3) {
		if f.Name == "chrome" {
			shown = append(shown, f.Value)
		}
	}
	if len(shown) != 1 || shown[0] != "false" {
		t.Errorf("config show's chrome for builder-3: %v", shown)
	}
}

// A project that sets mcp = [] in its defaults gives every agent the strict
// switch, and a kind cannot unset a list it inherits: a designer's Claude
// in Chrome, which no file names, may not load under it. mcp_strict = false
// keeps the file and drops the switch, and is in the hash.
//
// What it costs when this fails: a designer under a strict project starts
// with no browser, and nothing it can set brings it back.
func TestAKindTakesItsServersBesideClaudesOwn(t *testing.T) {
	t.Parallel()
	r := strings.Replace(roster, "cap      = 4\n", "cap      = 4\n\n[defaults]\nmcp = []\n", 1)
	tr := mustTree(t, map[string]string{"skein.toml": r, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": "mcp_strict = false\n[runtime.claude]\nchrome = true\n"})
	hub, b := resolve(t, tr, "hub"), resolve(t, tr, "builder-2")
	if !hub.Strict() {
		t.Error("hub, under the project's mcp = [], is not strict")
	}
	if b.Strict() || b.MCP == nil || b.Sources["mcp_strict"][0].File != path.Join("kinds", "builder.toml") {
		t.Errorf("builder-2: strict %v, mcp %v, from %v", b.Strict(), b.MCP, b.Sources["mcp_strict"])
	}
	strict := mustTree(t, map[string]string{"skein.toml": r, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": "[runtime.claude]\nchrome = true\n"})
	if s := resolve(t, strict, "builder-2"); !s.Strict() || s.Hash == b.Hash {
		t.Errorf("without mcp_strict: strict %v, and the hash must differ from %s: %s", s.Strict(), b.Hash, s.Hash)
	}
}

// config show names the line the parser read each key from: a key
// named in a comment above it, or in another key's value, does not move it.
//
// What it costs when this fails: config show sends a person to a comment
// for the line of the cap they want to change.
func TestConfigShowNamesTheRealLineOfAKey(t *testing.T) {
	t.Parallel()
	src := "# cap = 9 was the old cap; skein = \"x\" too\n" + strings.Replace(roster, `repo = "acme/hq" }`, `repo = "acme/hq", summary = "skein cap" }`, 1)
	tr := mustTree(t, map[string]string{"skein.toml": src, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": ""})
	e := resolve(t, tr, "hub")
	for key, want := range map[string]string{"cap": "skein.toml:5", "skein": "skein.toml:3"} {
		if got := e.Sources[key][0].String(); got != want {
			t.Errorf("%s came from %s, want %s", key, got, want)
		}
	}
}

// plugins_enabled is read in [runtime.claude] as an allow-list, the
// narrowest level that sets it winning: unset is nil, Claude's own, and
// left out of the hash; [] is no plugin. An id that is not
// name@marketplace is refused, and so is a misspelling of the key, which
// is in the security class.
//
// What it costs when this fails: a kind's list is widened by the project's,
// an agent that never set it reads as changed after an upgrade, or a typo
// in the key loads every plugin with a warning.
func TestPluginsEnabled(t *testing.T) {
	t.Parallel()
	files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n",
		"kinds/builder.toml":    "[runtime.claude]\nplugins_enabled = [\"skein@acme\", \"docs@acme\"]\n",
		"agents/builder-2.toml": "[runtime.claude]\nplugins_enabled = []\n"}
	tr := mustTree(t, files)
	if e := resolve(t, tr, "builder-2"); e.PluginsEnabled == nil || len(e.PluginsEnabled) != 0 {
		t.Errorf("the agent's [] wins over its kind's: %#v", e.PluginsEnabled)
	}
	delete(files, "agents/builder-2.toml")
	if e := resolve(t, mustTree(t, files), "builder-2"); !slices.Equal(e.PluginsEnabled, []string{"skein@acme", "docs@acme"}) {
		t.Errorf("the kind's list: %#v", e.PluginsEnabled)
	}
	hub := resolve(t, tr, "hub")
	if b, _ := json.Marshal(hub); hub.PluginsEnabled != nil || strings.Contains(string(b), "pluginsEnabled") {
		t.Errorf("unset is nil and not in the hash: %#v", hub.PluginsEnabled)
	}
	for body, want := range map[string]string{
		"[runtime.claude]\nplugins_enabled = [\"skein\"]\n":     `"skein" is not a plugin's id`,
		"plugins_enabled = [\"skein@acme\"]\n":                  "plugins_enabled",
		"[runtime.claude]\nplugin_enabled = [\"skein@acme\"]\n": "plugin_enabled is not a key of [runtime.claude]. Did you mean plugins_enabled?",
	} {
		bad := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": body}
		if _, err := tree(t, bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// skills_enabled is read in [runtime.claude] as an allow-list, as
// plugins_enabled is: the narrowest level that sets it wins, unset is nil
// and left out of the hash, [] is no skill, and a name with a path in it is
// refused (#136).
//
// What it costs when this fails: a kind's list is widened by the project's,
// or an agent that never set it reads as changed after an upgrade.
func TestSkillsEnabled(t *testing.T) {
	t.Parallel()
	files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n",
		"kinds/builder.toml":    "[runtime.claude]\nskills_enabled = [\"review\"]\n",
		"agents/builder-2.toml": "[runtime.claude]\nskills_enabled = []\n"}
	tr := mustTree(t, files)
	if e := resolve(t, tr, "builder-2"); e.SkillsEnabled == nil || len(e.SkillsEnabled) != 0 {
		t.Errorf("the agent's [] wins over its kind's: %#v", e.SkillsEnabled)
	}
	delete(files, "agents/builder-2.toml")
	if e := resolve(t, mustTree(t, files), "builder-2"); !slices.Equal(e.SkillsEnabled, []string{"review"}) {
		t.Errorf("the kind's list: %#v", e.SkillsEnabled)
	}
	hub := resolve(t, tr, "hub")
	if b, _ := json.Marshal(hub); hub.SkillsEnabled != nil || strings.Contains(string(b), "skillsEnabled") {
		t.Errorf("unset is nil and not in the hash: %#v", hub.SkillsEnabled)
	}
	bad := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": "[runtime.claude]\nskills_enabled = [\"../x\"]\n"}
	if _, err := tree(t, bad); err == nil || !strings.Contains(err.Error(), "is not a skill's name") {
		t.Errorf("a name with a path: %v", err)
	}
}

// claude_ai_skills is read in [runtime.claude], the narrowest level that
// sets it winning: unset is nil, Claude's own, and left out of the hash.
// config show and the plan show it as a field, so a roster that turns the
// synced skills off reads as a change the agent's next start applies. A
// value that is not true or false is refused, and so is a misspelling of the
// key, with the name it likely meant.
//
// What it costs when this fails: a kind's false is undone by the project's,
// an agent that never set it reads as changed after an upgrade, plan says
// nothing of a roster that turned the skills off, or a typo leaves them on.
func TestClaudeAISkillsKey(t *testing.T) {
	t.Parallel()
	files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n",
		"kinds/builder.toml":    "[runtime.claude]\nclaude_ai_skills = false\n",
		"agents/builder-2.toml": "[runtime.claude]\nclaude_ai_skills = true\n"}
	if e := resolve(t, mustTree(t, files), "builder-2"); e.ClaudeAISkills == nil || !*e.ClaudeAISkills {
		t.Errorf("the agent's true wins over its kind's false: %v", e.ClaudeAISkills)
	}
	delete(files, "agents/builder-2.toml")
	tr := mustTree(t, files)
	off := resolve(t, tr, "builder-2")
	if off.ClaudeAISkills == nil || *off.ClaudeAISkills {
		t.Errorf("the kind's false: %v", off.ClaudeAISkills)
	}
	hub := resolve(t, tr, "hub")
	if b, _ := json.Marshal(hub); hub.ClaudeAISkills != nil || strings.Contains(string(b), "claudeAiSkills") {
		t.Errorf("unset is nil and not in the hash: %v", hub.ClaudeAISkills)
	}
	was := off
	was.ClaudeAISkills = nil
	want := domainroster.Change{Field: "claude_ai_skills", Old: "", New: "false", Applies: domainroster.RestartResume}
	if got := domainroster.Diff(was, off); !slices.Contains(got, want) {
		t.Errorf("turning the synced skills off: %+v, want %+v among them", got, want)
	}
	for body, want := range map[string]string{
		"[runtime.claude]\nclaude_ai_skills = \"no\"\n": "claude_ai_skills",
		"claude_ai_skills = false\n":                    "claude_ai_skills",
		"[runtime.claude]\nclaude_ai_skill = false\n":   "claude_ai_skill is not a key of [runtime.claude]. Did you mean claude_ai_skills?",
	} {
		bad := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "x\n", "kinds/builder.toml": body}
		if _, err := tree(t, bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}
