package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// machine is a machine for the plugin's tests: its data and config folders
// of the test's own, and two skein binaries, installed and candidate, each
// an executable file. PATH holds neither until a test puts one on it.
type pluginMachine struct {
	data, conf, installed, candidate string
}

func newPluginMachine(t *testing.T) pluginMachine {
	t.Helper()
	m := pluginMachine{data: t.TempDir(), conf: t.TempDir()}
	for _, p := range []*string{&m.installed, &m.candidate} {
		d := t.TempDir()
		*p = skeinIn(t, d)
		if err := os.WriteFile(*p, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // an executable stand-in
			t.Fatal(err)
		}
		// skein compares binaries by their real paths, and a temp folder may
		// be a symlink, as macOS's /var/folders is
		r, err := filepath.EvalSymlinks(*p)
		if err != nil {
			t.Fatal(err)
		}
		*p = r
	}
	t.Setenv("XDG_DATA_HOME", m.data)
	t.Setenv("XDG_CONFIG_HOME", m.conf)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("PATH", t.TempDir())
	was, dry := skeinPath, con.DryRun()
	t.Cleanup(func() { skeinPath = was; con.SetDryRun(dry) })
	con.SetDryRun(false)
	return m
}

// A skein named through a link, as the Engine names the one beside it, is
// taken by its real path, as fleet init takes its own.
//
// What it costs when this fails: fleet init writes the plugin in one folder
// and the Engine looks in another, so no agent starts.
func TestSetSkeinTakesALinkByItsRealPath(t *testing.T) { //nolint:paralleltest // serial: newPluginMachine sets the environment
	m := newPluginMachine(t)
	link := filepath.Join(isolate.TempDir(t), "via")
	if err := os.Symlink(m.installed, link); err != nil {
		t.Fatal(err)
	}
	SetSkein(link)
	if got := skeinPath(); got != m.installed {
		t.Errorf("skein is %q, want %q", got, m.installed)
	}
}

// runAs makes p the binary that is running.
func runAs(p string) { skeinPath = func() string { return p } }

// onPath puts the folder of p on PATH.
func onPath(t *testing.T, p string) { t.Setenv("PATH", filepath.Dir(p)) }

func (m pluginMachine) machineHooks(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(envDirs(t).Data, "plugins", "claude", "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A start from a binary that is not the installed skein leaves the
// machine's plugin as it is, byte for byte, and writes a plugin of its own,
// whose hooks run it, for the agents it starts.
//
// What it costs when this fails: a build from a branch repoints every
// agent's hooks on the machine at itself, another project's fleet
// included, until a person runs setup again; deleted, every hook fails.
func TestACandidateLeavesTheMachinesPluginAlone(t *testing.T) {
	m := newPluginMachine(t)
	onPath(t, m.installed)
	runAs(m.installed)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	before := m.machineHooks(t)
	runAs(m.candidate)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(m.machineHooks(t), before) {
		t.Fatal("the candidate rewrote the machine's plugin")
	}
	dir, own, err := startPlugin(envDirs(t))
	if err != nil || !own || dir == filepath.Join(envDirs(t).Data, "plugins", "claude") {
		t.Fatalf("the candidate's starts use %s (own %v): %v", dir, own, err)
	}
	if got, err := pluginRuns(dir); err != nil || got != m.candidate {
		t.Errorf("its own plugin runs %q: %v", got, err)
	}
}

// A candidate run with a narrow PATH, no skein on it, still knows the
// installed skein by the binary the machine's plugin names, and leaves that
// plugin alone.
//
// What it costs when this fails: a script, launchd or a test helper that
// strips PATH brings the bug back.
func TestACandidateOnAnEmptyPathKnowsTheInstalledSkeinByThePlugin(t *testing.T) {
	m := newPluginMachine(t)
	if err := (claude.Plugin{}).WritePlugin(filepath.Join(envDirs(t).Data, "plugins", "claude"), hook.Plugin(m.installed)); err != nil {
		t.Fatal(err)
	}
	before := m.machineHooks(t)
	runAs(m.candidate)
	if got, from := installedSkein(envDirs(t)); got != m.installed || !strings.Contains(from, "plugin") {
		t.Errorf("installed: %s (from %s)", got, from)
	}
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(m.machineHooks(t), before) {
		t.Error("the candidate rewrote the machine's plugin")
	}
}

// The installed skein writes the machine's plugin back when it names
// another binary; machine.toml's [skein] path names the installed one over
// PATH; and on a fresh machine, with no skein anywhere, the running binary
// is the installed one, as before.
//
// What it costs when this fails: a plugin a candidate left stale stays so,
// a person's [skein] path is ignored, or a first setup writes no plugin.
func TestTheInstalledSkeinWritesTheMachinesPlugin(t *testing.T) {
	m := newPluginMachine(t)
	runAs(m.installed)
	if got, from := installedSkein(envDirs(t)); got != m.installed || !strings.Contains(from, "running") {
		t.Errorf("a fresh machine: %s (from %s)", got, from)
	}
	if err := (claude.Plugin{}).WritePlugin(filepath.Join(envDirs(t).Data, "plugins", "claude"), hook.Plugin(m.candidate)); err != nil {
		t.Fatal(err)
	}
	onPath(t, m.installed)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	if got, _ := pluginRuns(filepath.Join(envDirs(t).Data, "plugins", "claude")); got != m.installed {
		t.Errorf("the machine's plugin runs %s after the installed skein's setup", got)
	}
	if err := os.MkdirAll(envDirs(t).Config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDirs(t).Config, "machine.toml"), []byte("[skein]\npath = '"+m.candidate+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, from := installedSkein(envDirs(t)); got != m.candidate || !strings.Contains(from, "machine.toml") {
		t.Errorf("machine.toml's: %s (from %s)", got, from)
	}
}

// doctor names a machine plugin whose hooks run another binary than
// the installed skein, says where the installed skein was named, and names
// a candidate's plugin whose binary is gone.
//
// What it costs when this fails: a candidate's rewrite of the machine's
// plugin goes unseen until its binary is deleted and every hook fails.
func TestDoctorNamesAPluginThatRunsAnotherSkein(t *testing.T) {
	m := newPluginMachine(t)
	onPath(t, m.installed)
	if err := (claude.Plugin{}).WritePlugin(filepath.Join(envDirs(t).Data, "plugins", "claude"), hook.Plugin(m.candidate)); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "skein")
	if err := (claude.Plugin{}).WritePlugin(filepath.Join(envDirs(t).Data, "plugins", "claude-0123456789ab"), hook.Plugin(gone)); err != nil {
		t.Fatal(err)
	}
	r := readPlugins(t.Context(), envDirs(t))
	if r.Installed != m.installed || r.From != "PATH" || r.Machine != m.candidate {
		t.Errorf("read: %+v", r)
	}
	warn := strings.Join(pluginWarnings(envDirs(t), r), "\n")
	if !strings.Contains(warn, "the machine's plugin runs "+m.candidate+", not the installed skein "+m.installed) ||
		!strings.Contains(warn, "claude-0123456789ab runs "+gone+", which is gone") {
		t.Errorf("warnings:\n%s", warn)
	}
}

// A [skein] path that names a file that does not run fails closed:
// no plugin is written, the machine's or this binary's own, and doctor says
// the same. It never falls through to the skein on PATH.
//
// What it costs when this fails: a typo in [skein] path, or an uninstalled
// binary, has skein quietly take another skein for the installed one, the
// case the key is there to rule out.
func TestASkeinPathThatDoesNotRunFailsClosed(t *testing.T) {
	m := newPluginMachine(t)
	onPath(t, m.installed)
	runAs(m.installed)
	missing := filepath.Join(t.TempDir(), "skein")
	if err := os.MkdirAll(envDirs(t).Config, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDirs(t).Config, "machine.toml"), []byte("[skein]\npath = '"+missing+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "machine.toml [skein] path names " + missing + ", which does not run"
	if err := ensurePlugin(envDirs(t)); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("ensurePlugin: %v", err)
	}
	if exists(filepath.Join(envDirs(t).Data, "plugins")) {
		t.Error("a plugin was written")
	}
	if _, _, err := startPlugin(envDirs(t)); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("a start's plugin: %v", err)
	}
	if w := strings.Join(pluginWarnings(envDirs(t), readPlugins(t.Context(), envDirs(t))), "\n"); !strings.Contains(w, want) {
		t.Errorf("doctor: %s", w)
	}
}
