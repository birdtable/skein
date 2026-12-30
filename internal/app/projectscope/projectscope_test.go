package projectscope

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const roster = `project  = "%s"
skein    = "0.1"
launcher = "tmux"
cap      = 1

[[agent]]
name     = "builder"
role     = "builder"
repo     = "acme/shop"
worktree = "builder"
`

// write puts a skein.toml for project at dir/skein.toml and returns its path.
func write(t *testing.T, dir, project string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(p, []byte(strings.Replace(roster, "%s", project, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// register keeps name/file pairs in the registry of d's state folder.
func register(t *testing.T, d paths.Dirs, pairs ...string) {
	t.Helper()
	rows := projectfake.At(d.State)
	for i := 0; i+1 < len(pairs); i += 2 {
		if err := rows.PutProject(t.Context(), spec.ProjectEntry{Name: pairs[i], File: pairs[i+1], Registered: time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
}

// T-40: a registered file deleted is missing, a file naming another project
// is renamed, one that fails check is unreadable, and a spool folder with no
// entry is unregistered. None of them leaves the list.
//
// What it costs when this fails: a project drops off the overview quietly,
// the sidebar problem of 001.
func TestEveryProjectStaysInTheOverview(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if got, err := Projects(d); err != nil || len(got) != 0 {
		t.Fatalf("no registry should be no projects: %v %v", got, err)
	}
	root := isolate.TempDir(t)
	acme := write(t, filepath.Join(root, "acme"), "acme")
	tidy := write(t, filepath.Join(root, "tidy"), "shop")
	broken := filepath.Join(root, "broken", "skein.toml")
	_ = os.MkdirAll(filepath.Dir(broken), 0o700)
	_ = os.WriteFile(broken, []byte("project = "), 0o600)
	register(t, d, "acme", acme, "tidy", tidy, "gone", filepath.Join(root, "gone", "skein.toml"), "broken", broken)
	spool := filepath.Join(d.State, "loose", "events")
	if err := os.MkdirAll(spool, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := Projects(d)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"acme": OK, "broken": Unreadable, "gone": Missing, "loose": Unregistered, "tidy": Renamed}
	if len(got) != len(want) {
		t.Fatalf("%d projects, want %d: %+v", len(got), len(want), got)
	}
	for _, p := range got {
		if p.Status != want[p.Name] {
			t.Errorf("%s is %s, want %s (%v)", p.Name, p.Status, want[p.Name], p.Err)
		}
		if p.Status != OK && p.Err == nil {
			t.Errorf("%s is %s and says nothing of why", p.Name, p.Status)
		}
	}
	if e, ok, err := registry.Lookup(d, "acme"); err != nil || !ok || e.File != acme {
		t.Errorf("lookup: %+v %v %v", e, ok, err)
	}
	// the view's home lists what the registry holds, and never a state
	// folder left from a project nobody registered
	reg, err := Registered(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range reg {
		if p.Name == "loose" {
			t.Errorf("a state folder with no entry is listed as registered: %+v", p)
		}
	}
	if len(reg) != len(want)-1 {
		t.Errorf("%d registered, want %d", len(reg), len(want)-1)
	}
}

func TestAnUnreadRegistryIsAnErrorNeverEmpty(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	projectfake.At(d.State).(*projectfake.Projects).Down = errors.New("the Engine does not answer")
	if _, err := Projects(d); err == nil {
		t.Error("a registry that was not read said no projects")
	}
	if _, err := Resolve(Ask{Dirs: d, Project: "acme"}); err == nil {
		t.Error("--project over an unread registry resolved")
	}
}

// T-39, the scope rule: --project, --file, SKEIN_PROJECT, the walk up, then
// every project, first match winning.
//
// What it costs when this fails: a command in an agent's worktree reads
// another project, or a mistyped folder means every project.
func TestTheScopeIsD19sOrder(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	root := isolate.TempDir(t)
	acme := write(t, filepath.Join(root, "fleet"), "acme")
	tidy := write(t, filepath.Join(root, "tidy"), "tidy")
	register(t, d, "acme", acme, "tidy", tidy)
	deep := filepath.Join(root, "fleet", "runs", "shop")
	empty := filepath.Join(root, "elsewhere")
	for _, d := range []string{deep, empty} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		ask  Ask
		how  How
		proj string
	}{
		{"--all wins", Ask{All: true, Project: "acme", Cwd: deep}, ByAll, ""},
		{"--project", Ask{Project: "tidy", File: acme, Cwd: deep}, ByProject, "tidy"},
		{"--file", Ask{File: tidy, Env: "acme", Cwd: deep}, ByFile, "tidy"},
		{"SKEIN_PROJECT", Ask{Env: "tidy", Cwd: deep}, ByEnv, "tidy"},
		{"an unregistered SKEIN_PROJECT walks", Ask{Env: "shop", Cwd: deep}, ByWalk, "acme"},
		{"two levels up", Ask{Cwd: deep, Home: root}, ByWalk, "acme"},
		{"nothing above", Ask{Cwd: empty, Home: root}, ByAll, ""},
	}
	for _, c := range cases {
		c.ask.Dirs = d
		got, err := Resolve(c.ask)
		if err != nil || got.How != c.how || got.Name != c.proj {
			t.Errorf("%s: %+v %v, want %s %q", c.name, got, err, c.how, c.proj)
		}
	}
	if _, err := Resolve(Ask{Dirs: d, Project: "shop"}); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("an unknown --project: %v", err)
	}
	// --all decides the scope, but a --project it does not hold is
	// still a typo, and --all --project ghost read every project.
	if _, err := Resolve(Ask{Dirs: d, All: true, Project: "shop", Cwd: deep}); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("an unknown --project under --all: %v", err)
	}
	if _, err := Resolve(Ask{Dirs: d, File: filepath.Join(empty, "skein.toml")}); err == nil {
		t.Error("a --file that is not there resolved")
	}
}

// The walk stops at the home folder's parent, so a skein.toml above home is
// never somebody's project by accident.
func TestTheWalkStopsAboveHome(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	write(t, root, "acme")
	home := filepath.Join(root, "home", "me")
	work := filepath.Join(home, "src")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := WalkUp(work, home); got != "" {
		t.Errorf("walked past home to %s", got)
	}
	if got := WalkUp(work, filepath.Join(isolate.TempDir(t), "x")); got != filepath.Join(root, "skein.toml") {
		t.Errorf("the walk found %q", got)
	}
	if WalkUp("", "") != "" {
		t.Error("an empty folder walked")
	}
}
