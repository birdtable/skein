package acceptance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// #289, slice 1: `add` takes --model, --effort, --context, --summary and
// --start on-demand, so a new agent is one command. The settings go to the
// agent's own file, checked by the keys table check uses; the summary and
// the start go on its roster line. A dry run writes nothing (R1), and check
// and plan are green after --apply.
//
// What it costs when this fails: a new agent is added by hand-editing two
// files, or a setting add wrote is one check refuses.
func TestAddWritesAnAgentsSettingsAndCheckAndPlanStayGreen(t *testing.T) {
	t.Parallel()
	dir, _, run := grown(t)
	if r := run("fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster, agentFile := filepath.Join(dir, "skein.toml"), filepath.Join(dir, "agents", "builder-2.toml")
	was, _ := os.ReadFile(roster)
	add := []string{"agent", "add", "builder-2", "--kind", "builder", "--model", "sonnet", "--effort", "high", "--context", "200000",
		"--summary", "Fixes the small tickets", "--start", "on-demand"}

	r := run(append(slices.Clone(add), "--dry-run")...)
	if r.Code != 0 || !strings.Contains(r.Out(), "agents/builder-2.toml") || !strings.Contains(r.Out(), `model = "sonnet"`) ||
		!strings.Contains(r.Out(), `effort = "high"`) {
		t.Fatalf("a dry add: exit %d:\n%s", r.Code, r.Out())
	}
	if now, _ := os.ReadFile(roster); string(now) != string(was) {
		t.Fatalf("a dry add wrote the roster:\n%s", now)
	}
	if _, err := os.Stat(agentFile); err == nil {
		t.Fatal("a dry add wrote the agent's file")
	}

	if r := run(append(add, "--apply")...); r.Code != 0 {
		t.Fatalf("add --apply: exit %d:\n%s", r.Code, r.Out())
	}
	b, _ := os.ReadFile(agentFile)
	if string(b) != "model = \"sonnet\"\neffort = \"high\"\ncontext = 200000\n" {
		t.Errorf("the agent's file:\n%s", b)
	}
	now, _ := os.ReadFile(roster)
	if !strings.Contains(string(now), `start = "on-demand"`) || !strings.Contains(string(now), `summary = "Fixes the small tickets"`) {
		t.Errorf("the roster line:\n%s", now)
	}
	if r := run("fleet", "check"); r.Code != 0 {
		t.Errorf("check after add: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "-n"); r.Code != 0 || !strings.Contains(r.Out(), "builder-2") || !strings.Contains(r.Out(), "on-demand") {
		t.Errorf("plan after add: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "show", "builder-2"); r.Code != 0 || !strings.Contains(r.Out(), "sonnet") || !strings.Contains(r.Out(), "200,000") {
		t.Errorf("config show: exit %d:\n%s", r.Code, r.Out())
	}

	// a value the keys table refuses is refused before anything is written
	if r := run("agent", "add", "builder-3", "--kind", "Builder", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "skein kind lists the kinds there are") {
		t.Errorf("add of a kind's name it can't take: exit %d, want usage naming skein kind:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "builder-3", "--kind", "builder", "--effort", "loud", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), `--effort: "loud" is not one of`) || strings.Count(r.Out(), "loud") != 1 {
		t.Errorf("a bad effort: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "builder-3", "--kind", "builder", "--context", "5", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "--context: 5 ") || strings.Count(r.Out()[max(strings.Index(r.Out(), "error:"), 0):], "5") != 1 {
		t.Errorf("a bad context: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "add", "builder-3", "--kind", "builder", "--start", "never", "--apply"); r.Code == 0 {
		t.Errorf("a bad start was added:\n%s", r.Out())
	}
	if after, _ := os.ReadFile(roster); string(after) != string(now) {
		t.Errorf("a refused add wrote the roster:\n%s", after)
	}
	if _, err := os.Stat(filepath.Join(dir, "agents", "builder-3.toml")); err == nil {
		t.Error("a refused add wrote an agent's file")
	}
}

// A roster that can't be written leaves no agents/NAME.toml behind: a later
// add of the same name would be refused for a file it did not write.
//
// What it costs when this fails: a failed add strands a settings file that
// the next add stops on.
func TestAddLeavesNoAgentFileWhenTheRosterWontWrite(t *testing.T) {
	t.Parallel()
	dir, _, run := grown(t)
	if r := run("fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	// the first add makes kinds/ and agents/, so the failing one writes only the roster
	if r := run("agent", "add", "builder-3", "--kind", "builder", "--model", "sonnet", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	// a folder the roster can't be replaced in, while agents/ still takes a file
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // a test folder, put back below
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:errcheck,gosec // the temp folder is removed after
	r := run("agent", "add", "builder-4", "--kind", "builder", "--model", "sonnet", "--apply")
	if r.Code == 0 || !strings.Contains(r.Out(), "could not write") {
		t.Fatalf("add with a roster that won't write: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(filepath.Join(dir, "agents", "builder-4.toml")); err == nil {
		t.Error("a failed add left the agent's file behind")
	}
}
