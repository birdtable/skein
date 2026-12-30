package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Every command that reaches plan.Apply's trust step
// names, in the dry run's plan, the folder it trusts and the file it writes
// that trust to, as plan and up did: start (and its --json), run, release,
// send's wake and a team change's restart, and the dry run writes nothing;
// the restart itself says it as it makes it. A command that starts
// an agent and is not in this table is one a person can't read the write
// of before it is made.
//
// What it costs when this fails: skein agent start NAME writes the
// person's ~/.claude.json, and the plan it showed said nothing of it.
func TestEveryPathToAStartNamesTheTrustItWrites(t *testing.T) {
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 3

[agents]
maker = { kind = "builder", repo = "me/acme" }
`)
	p.worktree(t, "maker")
	swap(t, &untrustedIn, func(context.Context, spec.Git, []claude.Home, string, string) string { return "/box/acme" })
	global := filepath.Join(p.claude, ".claude.json")
	_ = os.WriteFile(global, []byte("{}"), 0o600)
	// the scratch is not made yet: the plan names it all the same
	scratch := string(filepath.Separator) + filepath.Join("maker", "scratch")
	dryRun(t, true)
	for _, c := range []struct {
		name, agent string
		run         func() int
	}{
		{"plan", "maker", func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }},
		{"up", "maker", func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }},
		{"start", "maker", func() int { return Start(StartOptions{File: p.file, Name: "maker"}) }},
		{"start's plan --json", "maker", func() int {
			pl, code := keptPlan(t, func() int { return Start(StartOptions{File: p.file, Name: "maker"}) })
			return max(code, printJSON(pl))
		}},
		{"run", "builder-", func() int { return Run(t.Context(), RunOptions{File: p.file, Kind: "builder", Task: "list callers"}) }},
		{"release", "maker", func() int {
			_ = inbox.Post(t.Context(), envDirs(t), "acme", "maker", inbox.Note{ID: "n-1", At: fleetNow(), From: "hub", Text: "B-1 is yours"})
			return Release(ReleaseOptions{File: p.file, Name: "maker"})
		}},
		{"send", "maker", func() int { return Send(SendOptions{File: p.file, Name: "maker", Text: "B-2 is yours"}) }},
		{"team (the restart of what runs)", "maker", func() int { return Team(t.Context(), TeamOptions{File: p.file, Team: "core", Cap: 4}) }},
	} {
		out, _ := capture(t, c.run)
		says(t, c.name, out, c.agent, "has not trusted /box/acme", `the start trusts it first, setting projects[`, `/box/acme`, `].hasTrustDialogAccepted in the .claude.json of home default (once per clone)`)
		named := scratch
		if strings.HasSuffix(c.name, "--json") {
			named = strings.Trim(js(scratch), `"`)
		}
		if c.name != "run" { // an instance's scratch is named for the instance
			says(t, c.name, out, "a directory this start adds: the start trusts it first, setting projects[", named)
		}
	}
	if b, _ := os.ReadFile(global); string(b) != "{}" { //nolint:errcheck // the test's own file
		t.Errorf("a dry run wrote the trust:\n%s", b)
	}

	// a config change's restart, once its agent stood down, says the write
	// as it makes it, as the team's dry run named it
	tr, code := loadTree(envDirs(t), p.file)
	if tr == nil {
		t.Fatalf("roster: exit %d", code)
	}
	a, _ := tr.Formation.Agent("maker")
	dryRun(t, false)
	out, _ := capture(t, func() int {
		if err := (machineLife{}).Start(context.Background(), target(t.Context(), envDirs(t), tr.Formation, a), false); err != nil {
			t.Logf("restart: %v", err)
		}
		return 0
	})
	says(t, "restart", out, "maker: the runtime in default has not trusted /box/acme", "].hasTrustDialogAccepted in the .claude.json of home default (once per clone)")
}
