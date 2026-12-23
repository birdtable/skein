package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// golden holds got to testdata/golden/name; SKEIN_GOLDEN=write (make
// goldens) writes it again for review.
func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", "golden", name)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v: run make goldens", err)
	}
	if string(want) != got {
		t.Errorf("%s is not what is printed now (make goldens writes it again):\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// the example config tree, with its machine.toml as this machine's.
func acmeTree(t *testing.T) string {
	t.Helper()
	xdg := fixtures.ConfigHome()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t))                    // where Windows has them
	if at := envDirs(t).Config; at != filepath.Join(xdg, "skein") { // no XDG layout: the machine's files go where skein reads them
		if err := os.CopyFS(at, os.DirFS(filepath.Join(xdg, "skein"))); err != nil {
			t.Fatal(err)
		}
	}
	return fixtures.Roster("acme")
}

// config show, held by golden files: an agent, an instance of a kind, and
// the JSON a later command reads.
//
// What it costs when this fails: config show names the wrong file for a
// value, which is the one thing a person runs it to learn.
func TestGoldenConfigShow(t *testing.T) {
	file := acmeTree(t)
	for _, c := range []struct {
		name, agent string
		json, kind  bool
	}{{"config-show-web-builder.txt", "web-builder", false, false}, {"config-show-reviewer.txt", "reviewer", false, true}, {"config-show-hub.json", "hub", true, false}} {
		out, code := capture(t, func() int {
			return ConfigShow(envDirs(t), ConfigOptions{File: file, Agent: c.agent, JSON: c.json, Kind: c.kind})
		})
		if code != 0 {
			t.Fatalf("%s: exit %d:\n%s", c.agent, code, out)
		}
		golden(t, c.name, out)
	}
	out, code := capture(t, func() int { return ConfigShow(envDirs(t), ConfigOptions{File: file, Agent: "web-bulder"}) })
	if code != ending.Code(ending.Usage) {
		t.Errorf("an unknown agent: exit %d", code)
	}
	says(t, "unknown", out, "Did you mean web-builder?")
}

// config diff: unread before any start (69), the same after one (0), and
// each change with what it takes once the files move (2).
//
// What it costs when this fails: config diff says nothing changed when the files moved, or says changed before any start.
func TestConfigDiffReadsTheStartsHash(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	roster := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(roster, []byte(soloRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	o := ConfigOptions{File: roster, Agent: "builder"}
	if out, code := capture(t, func() int { return ConfigDiff(envDirs(t), o) }); code != ending.Code(ending.Failed) {
		t.Fatalf("before a start: exit %d:\n%s", code, out)
	}
	tr, err := rostertree.Load(rostertree.Paths{Roster: roster})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := tr.Resolve("builder")
	if err := startconfig.Record(t.Context(), envDirs(t), e); err != nil {
		t.Fatal(err)
	}
	if out, code := capture(t, func() int { return ConfigDiff(envDirs(t), o) }); code != 0 || !strings.Contains(out, "as it started") {
		t.Fatalf("as started: exit %d:\n%s", code, out)
	}
	if told := func() (told []ui.Outcome) {
		detailed(t, func() int {
			defer func() { told = ui.Outcomes() }()
			return ConfigDiff(envDirs(t), o)
		})
		return told
	}(); !slices.Equal(told, []ui.Outcome{{Name: "builder", Result: ui.ResultSame}}) {
		t.Errorf("an unchanged config told %+v", told)
	}
	if err := os.MkdirAll(filepath.Join(dir, "kinds"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kinds", "builder.toml"), []byte("model = \"opus\"\ncontext = 400_000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return ConfigDiff(envDirs(t), o) })
	if code != ending.Code(ending.Failed) {
		t.Fatalf("changed: exit %d:\n%s", code, out)
	}
	golden(t, "config-diff.txt", strings.ReplaceAll(out, e.Hash, "<started>"))

	// its --json answer says the agent differs, with each change
	var told []ui.Outcome
	d, _ := detailed(t, func() int {
		defer func() { told = ui.Outcomes() }()
		return ConfigDiff(envDirs(t), o)
	})
	if r, ok := d.Diff.(DiffReport); !ok || r.Started != e.Hash || len(r.Changes) == 0 || !slices.Equal(told, []ui.Outcome{{Name: "builder", Result: ui.ResultDiffers}}) {
		t.Errorf("a changed config told %+v and kept %+v", told, d.Diff)
	}
}

const soloRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 1

[agents]
builder = { kind = "builder", repo = "me/tidy" }
`

// init writes the small project, one file of a few lines, and the team of
// three: a lead, a builder and e2e, each of a starter kind, no folder but
// docs/runs.
//
// What it costs when this fails: init writes a starter other than the one the docs show, with a folder it should not make.
func TestGoldenInit(t *testing.T) {
	dryRun(t, false)
	for _, n := range []int{1, 3, 4} {
		freshMachine(t) // each is called tidy, and a machine has one of a name
		dir := t.TempDir()
		o := InitOptions{Dir: dir, Project: "tidy", Repo: "me/tidy", Pin: "0.1", Team: n, Now: time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)}
		out, code := capture(t, func() int { return Init(t.Context(), o) })
		if code != 0 {
			t.Fatalf("--team %d: exit %d:\n%s", n, code, out)
		}
		b, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
		golden(t, "init-team-"+string(rune('0'+n))+".toml", string(b))
		if _, err := os.Stat(filepath.Join(dir, "kinds")); err == nil {
			t.Errorf("--team %d wrote kinds/", n)
		}
		if out, code := capture(t, func() int { return Check(filepath.Join(dir, "skein.toml")) }); code != 0 || strings.Contains(out, "warning") {
			t.Errorf("--team %d: check exit %d:\n%s", n, code, out)
		}
	}
	if n := strings.Count(soloRoster, "\n"); n > 8 {
		t.Errorf("the smallest roster is %d lines", n)
	}
	if out, code := capture(t, func() int { return Init(t.Context(), InitOptions{Dir: t.TempDir(), Pin: "0.1", Team: 9}) }); code != ending.Code(ending.Usage) || !strings.Contains(out, "--agents 9: a team") {
		t.Errorf("--agents 9: exit %d:\n%s", code, out)
	}
}

// add writes nothing in a dry run, and else a line in [agents] and the kind's
// file from its starter; the agent already there keeps its config to the
// hash, so a project grows without one restart.
//
// What it costs when this fails: adding a second agent changes the first,
// or a dry run writes.
func TestGoldenAddGrowsASoloProjectWithoutChangingIt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	roster := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(roster, []byte(soloRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	hash := func() string {
		tr, err := rostertree.Load(rostertree.Paths{Roster: roster})
		if err != nil {
			t.Fatal(err)
		}
		e, _ := tr.Resolve("builder")
		return e.Hash
	}
	before := hash()
	dryRun(t, true)
	out, code := capture(t, func() int { return Add(envDirs(t), AddOptions{File: roster, Name: "e2e", Kind: "e2e"}) })
	if b, _ := os.ReadFile(roster); code != 0 || string(b) != soloRoster {
		t.Fatalf("a dry run wrote, or failed (exit %d):\n%s", code, out)
	}
	golden(t, "add-dry-run.txt", out)
	con.SetDryRun(false)
	for _, o := range []AddOptions{{Name: "e2e", Kind: "e2e"}, {Name: "builder-2", Kind: "builder", ReportsTo: "builder"}} {
		o.File = roster
		if out, code := capture(t, func() int { return Add(envDirs(t), o) }); code != 0 {
			t.Fatalf("%s: exit %d:\n%s", o.Name, code, out)
		}
	}
	b, _ := os.ReadFile(roster)
	golden(t, "add-skein.toml", string(b))
	k, _ := os.ReadFile(filepath.Join(dir, "kinds", "e2e.toml"))
	golden(t, "add-kinds-e2e.toml", string(k))
	if after := hash(); after != before {
		t.Errorf("adding agents changed builder's config: %s to %s", before, after)
	}
	for _, c := range []struct {
		o    AddOptions
		want string
	}{
		{AddOptions{Name: "e2e", Kind: "e2e"}, "e2e is in the roster already"},
		{AddOptions{Name: "Big", Kind: "e2e"}, "is not a name"},
		{AddOptions{Name: "x", Kind: "e2e", Team: "core"}, "there is no [teams.core]"},
		{AddOptions{Name: "x", Kind: "e2e", ReportsTo: "nobody"}, "--reports-to nobody is not an agent"},
	} {
		c.o.File = roster
		out, code := capture(t, func() int { return Add(envDirs(t), c.o) })
		if code != ending.Code(ending.Usage) || !strings.Contains(out, c.want) {
			t.Errorf("%+v: exit %d, want %q:\n%s", c.o, code, c.want, out)
		}
	}
}

// add never writes a kind's file that an [[agent]] block's role would
// take: the old roster is split first.
//
// What it costs when this fails: add rewrites a kind's file that an old roster's role already takes.
func TestAddLeavesAnOldRostersRolesAlone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	dir := t.TempDir()
	b, _ := os.ReadFile("../../app/rostertree/testdata/acme.toml")
	roster := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(roster, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Add(envDirs(t), AddOptions{File: roster, Name: "builder-3", Kind: "builder"}) })
	if code != ending.Code(ending.Usage) || !strings.Contains(out, "write it as an [agents] line first") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// resume_max is acted on: config show carries no note that nothing
// reads it, and config diff says a change to it takes the next start, never a
// restart.
//
// What it costs when this fails: config show says a value that the start's
// rule reads is read by nothing, or config diff asks for every agent's
// restart to apply a value the next start reads anyway.
func TestResumeMaxTakesTheNextStart(t *testing.T) {
	t.Parallel()
	e := domainroster.Effective{Agent: "hub", Kind: "lead", Hash: "abc", ResumeMax: 100_000, Sources: map[string][]domainroster.Source{}}
	if got := Show(e, [2]string{}, nil); strings.Contains(got, "nothing acts on it") {
		t.Errorf("config show:\n%s", got)
	}
	was := e
	was.ResumeMax = 0
	ch := domainroster.Diff(was, e)
	if len(ch) != 1 || ch[0].Field != "resume_max" || ch[0].Applies != domainroster.NextStart {
		t.Errorf("config diff: %+v", ch)
	}
	if got := worst(ch); got != domainroster.NextCompaction {
		t.Errorf("a resume_max change takes %q, and team restarts for it", got)
	}
}
