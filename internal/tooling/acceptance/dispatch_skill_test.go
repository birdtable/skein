package acceptance

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/hook"
)

// #131: the dispatch skill's send line, with its placeholders filled in,
// runs through the binary against the fake tmux: it starts a sleeping agent
// with the issue's url as its first prompt, and under --dry-run posts and
// starts nothing.
//
// What it costs when this fails: the skill tells a lead to run a line that
// skein refuses, and the dispatch is lost at the first step.
func TestTheDispatchSkillsSendLineStartsTheAgentWithTheIssueUrl(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if onDemand == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	var line string
	for _, c := range strings.Split(hook.DispatchSkill, "`") {
		if strings.HasPrefix(c, "skein agent send ") && strings.HasSuffix(c, " --apply") {
			line = c
		}
	}
	if line == "" {
		t.Fatalf("the skill names no skein agent send --apply line:\n%s", hook.DispatchSkill)
	}
	url := "https://github.com/me/tidy/issues/41"
	args := strings.Fields(strings.NewReplacer("<agent>", "builder-1", "<issue url>", url).Replace(line))[1:]
	dry := run(append(slices.Clone(args[:len(args)-1]), "--dry-run")...)
	if dry.Code != 0 || !strings.Contains(dry.Out(), "would post") || strings.Contains(calls(t, env), "new-session") {
		t.Fatalf("a dry send: exit %d:\n%s\n%s", dry.Code, dry.Out(), calls(t, env))
	}
	if r := run(args...); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("%s: exit %d:\n%s", line, r.Code, r.Out())
	}
	if c := calls(t, env); strings.Count(c, "new-session -d -s tidy_builder-1") != 1 || !strings.Contains(c, url) {
		t.Errorf("the started agent does not carry the issue's url:\n%s", c)
	}
}
