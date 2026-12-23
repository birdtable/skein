package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupRoster is the roster the setup rows run in: one builder of me/tidy
// whose clone is not there, with trust_folders off, so setup's one step for a
// person is to trust it (a start that trusts its folders leaves none).
const setupRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 1
trust_folders = false

[agents]
builder = { kind = "builder", repo = "me/tidy" }
`

// setupKind is the builder kind with two add_dirs folders that are not there.
const setupKind = "add_dirs = [\"notes\", \"refs\"]\n"

// setupFlagRows are setup's flags, each through the binary in a home of its
// own (hard rule 12, R1). A dry run says what it
// would write and writes nothing; --apply writes the plugin and registers the
// project outside the folder, so the folder is left as it was, and what is left
// for a person is counted: the clone's trust is one step, and each
// add_dirs folder that is not there is one more.
var setupFlagRows = []flagRow{
	{name: "setup dry run says which plugin files it would write", args: []string{"fleet", "init", "--file", "skein.toml", "--dry-run"}, flags: []string{"--file"},
		files: map[string]string{"skein.toml": setupRoster}, code: 0,
		stdout: []string{"would write", "hooks/hooks.json", "would register   tidy", "dry run, nothing written"}},
	{name: "setup --apply writes the plugin and registers the project", args: []string{"fleet", "init", "--apply"}, flags: []string{"--apply"}, engine: true,
		files: map[string]string{"skein.toml": setupRoster}, code: 0,
		stdout: []string{"  write ", "hooks/hooks.json", "  register   tidy"}},
	{name: "setup --apply with one step left says 1 step is yours", args: []string{"fleet", "init", "--apply"}, flags: []string{"--apply"}, engine: true,
		files: map[string]string{"skein.toml": setupRoster}, code: 0,
		stdout: []string{"the plugin is written; 1 step is yours"}},
	{name: "setup --apply with two add_dirs missing says 3 steps are yours", args: []string{"fleet", "init", "--apply"}, flags: []string{"--apply"}, engine: true,
		files: map[string]string{"skein.toml": setupRoster, "kinds/builder.toml": setupKind}, code: 0,
		stdout: []string{"the plugin is written; 3 steps are yours", "make ", "(add_dirs of builder-1)"}},
}

// Each of setup's flags holds through the binary, in parallel.
//
// What it costs when this fails: a dry setup writes a plugin it only planned,
// or a person is told "1 steps are yours" and cannot tell what is left.
func TestSetupsFlagsHoldAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, setupFlagRows)
}

// Setup in a made-up home, step by step: the dry run writes no plugin file,
// --apply writes them all and registers the project, a second --apply has
// nothing to write for the plugin, and a clone that is there leaves only the
// add_dirs folders as steps: one is `1 step is yours`, two `2 steps are
// yours`.
//
// What it costs when this fails: setup rewrites the plugin on every run, so
// Claude sees a changed file each time, or the count of what a person
// must still do is wrong.
func TestSetupWritesOnceAndCountsWhatIsLeft(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	env["HOME"] = t.TempDir()
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	plugins := filepath.Join(env["XDG_DATA_HOME"], "skein", "plugins")
	files := func() int {
		n := 0
		_ = filepath.WalkDir(plugins, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	// init wrote the plugin already; a clone that never ran init has none
	if err := os.RemoveAll(plugins); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "init", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "would write") || files() != 0 {
		t.Fatalf("setup dry run: exit %d, %d plugin files:\n%s", r.Code, files(), r.Out())
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "  write ") {
		t.Fatalf("setup --apply: exit %d:\n%s", r.Code, r.Out())
	}
	written := files()
	if written == 0 {
		t.Fatalf("setup --apply wrote no plugin file under %s", plugins)
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 || strings.Contains(r.Out(), "  write ") || files() != written {
		t.Errorf("a second setup --apply: exit %d, %d files, want %d and nothing to write:\n%s", r.Code, files(), written, r.Out())
	}

	if err := os.MkdirAll(filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "repos", "me", "tidy", ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "init", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "the machine is ready") {
		t.Errorf("setup with the clone there and no add_dirs: exit %d, want the machine ready:\n%s", r.Code, r.Out())
	}
	kind := filepath.Join(dir, "kinds", "builder.toml")
	if err := os.MkdirAll(filepath.Dir(kind), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ dirs, want string }{
		{`["notes"]`, "1 step is yours"},
		{`["notes", "refs"]`, "2 steps are yours"},
	} {
		if err := os.WriteFile(kind, []byte("add_dirs = "+c.dirs+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if r := run("fleet", "init", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "the plugin is written; "+c.want) {
			t.Errorf("add_dirs %s: exit %d, want %q:\n%s", c.dirs, r.Code, c.want, r.Out())
		}
	}

}
