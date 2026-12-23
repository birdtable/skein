package rostertree

import "testing"

// A kind's file sets the model, effort and subagent model each agent of
// its role starts with, in an [agents] line or an [[agent]] block, and each
// instance of it; an agent's own file sets its own above the kind's.
//
// What it costs when this fails: a kind's settings, which live only in
// kinds/ since v0.4.0, never reach a launch, and every agent starts on
// Claude's defaults.
func TestAKindFileSetsWhatALaunchTakes(t *testing.T) {
	t.Parallel()
	kind := "model = \"sonnet\"\neffort = \"medium\"\nsubagent_model = \"haiku\"\n"
	block := "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 4\n\n" +
		"[[agent]]\nname = \"builder-4\"\nrole = \"builder\"\nrepo = \"acme/shop\"\nworktree = \"builder-4\"\n"
	for name, files := range map[string]map[string]string{
		"an [agents] line": {"skein.toml": roster, "kinds/builder.toml": kind, "kinds/orchestrator.md": "x\n",
			"agents/builder-3.toml": "model = \"opus\"\n"},
		"an [[agent]] block": {"skein.toml": block, "kinds/builder.toml": kind},
	} {
		tr := mustTree(t, files)
		for _, agent := range append(tr.Agents(), "builder") {
			if agent == "hub" {
				continue
			}
			e := resolve(t, tr, agent)
			model := "sonnet"
			if agent == "builder-3" {
				model = "opus"
			}
			if e.Model != model || e.Effort != "medium" || e.SubagentModel != "haiku" {
				t.Errorf("%s: %s starts on %q, %q, %q, want %q, medium, haiku", name, agent, e.Model, e.Effort, e.SubagentModel, model)
			}
		}
	}
}
