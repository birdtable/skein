package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// licenceProject is a project whose one agent is pinned to the home "work",
// with the default home holding three subagents and two hook events, and the
// work home whatever the test lays down.
func licenceProject(t *testing.T) (p *project, work string) {
	t.Helper()
	p = newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 3

[defaults]
account = "work"

[agents]
maker = { kind = "builder", repo = "me/acme" }
`)
	p.worktree(t, "maker")
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "" })
	work = t.TempDir()
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "skein")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "machine.toml"), []byte("[accounts]\nhomes = [{ label = \"work\", dir = \""+work+"\" }]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(p.claude, "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"reviewer.md", "scout.md", "writer.md"} {
		if err := os.WriteFile(filepath.Join(p.claude, "agents", n), []byte("made up"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(p.claude, "settings.json"), []byte(`{"hooks":{"PreToolUse":[],"Stop":[]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return p, work
}

// plan names what a home lacks that the default home has, as a
// warning with counts and names only, and writes nothing to either home.
// A home that has them is not named.
//
// What it costs when this fails: an agent moved to another licence loses its
// subagents and hooks and nobody was told why it behaves differently.
func TestPlanNamesWhatAHomeLacksThatTheDefaultHas(t *testing.T) {
	p, work := licenceProject(t)
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "plan", out, "the work home has no agents/ (the default has 3)", "the work home has no hooks in settings.json (the default has 2)")
	for _, f := range []string{"agents", "settings.json"} {
		if _, err := os.Stat(filepath.Join(work, f)); err == nil {
			t.Errorf("plan wrote %s in the work home", f)
		}
	}

	// the work home has them
	if err := os.MkdirAll(filepath.Join(work, "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "agents", "own.md"), []byte("made up"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "settings.json"), []byte(`{"hooks":{"Stop":[]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	if strings.Contains(out, "the work home has no") {
		t.Errorf("plan named what the work home has:\n%s", out)
	}
}

// doctor says a home holds an organisation's policy by the
// file's name alone, and says what a home lacks that the default has; the
// policy file's contents appear nowhere.
//
// What it costs when this fails: a policy that limits a licence is found one
// refused tool call at a time, or its contents leave the machine.
func TestDoctorSaysAnOrganisationsPolicyApplies(t *testing.T) {
	p, work := licenceProject(t)
	if err := os.WriteFile(filepath.Join(work, "policy-limits.json"), []byte(`{"secretKey":"hunter2-made-up"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := capture(t, func() int { return Doctor(DoctorOptions{File: p.file}) })
	says(t, "doctor", out, "work: an organisation's policy applies (policy-limits.json)", "the work home has no agents/ (the default has 3)", "the work home has no hooks in settings.json (the default has 2)")
	if strings.Contains(out, "hunter2") || strings.Contains(out, "secretKey") {
		t.Errorf("doctor printed the policy's contents:\n%s", out)
	}
	js, _ := capture(t, func() int { return Doctor(DoctorOptions{File: p.file, JSON: true}) })
	var r DoctorReport
	if err := json.Unmarshal([]byte(js), &r); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(js, "hunter2") || !strings.Contains(strings.Join(r.Warnings, "\n"), "work: an organisation's policy applies") {
		t.Errorf("doctor --json:\n%s", js)
	}
	if _, err := os.Stat(filepath.Join(work, "agents")); err == nil {
		t.Error("doctor wrote agents/ in the work home")
	}
}

// A launcher that cannot carry the account refuses a start on a home
// other than the default, with that reason, and still starts on the default.
//
// What it costs when this fails: a start pinned to the work licence runs on
// the default one, charged and cached on the wrong account.
func TestALauncherThatCannotCarryTheAccountRefusesAStartOnAnotherHome(t *testing.T) {
	p, _ := licenceProject(t)
	p.fake.Caps.NoAccount = true
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "plan", out, "1 refused", "maker", "cannot carry the account", "a start on home work is refused")
	if strings.Contains(out, "would start") {
		t.Errorf("plan still starts maker:\n%s", out)
	}

	// the default home is carried by every launcher
	if err := os.WriteFile(p.file, []byte(strings.Replace(mustRead(t, p.file), "account = \"work\"", "account = \"default\"", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ = capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "plan on the default home", out, "would start", "maker")
	if strings.Contains(out, "cannot carry the account") {
		t.Errorf("plan refused the default home:\n%s", out)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
