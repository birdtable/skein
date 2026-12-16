package formation

import (
	"fmt"
	"slices"
)

// Starter is the skein.toml `skein init` writes for a simple project: one
// builder, launcher tmux, cap 1, on one line
// of [agents] whose kind is skein's starter builder, so a
// small project is this file and nothing else. version is the skein the
// project pins, repo the owner/name it works in.
func Starter(project, version, repo string) []byte {
	return fmt.Appendf(nil, `# The agents this project has, for skein. The README's "How it works" says what goes in each file.
project  = %q
skein    = %q
launcher = "tmux"
cap      = 1

[agents]
builder = { kind = "builder", repo = %q }
`, project, version, repo)
}

// Children are the agents that report to name, in roster order.
func (f *Formation) Children(name string) []Agent {
	var out []Agent
	for _, a := range f.Agents {
		if a.Parent() == name {
			out = append(out, a)
		}
	}
	return out
}

// Depth is how many levels of agents hang below name, as check says the
// roster's shape. Validate has ruled out loops.
func (f *Formation) Depth(name string) int {
	d := 0
	for _, c := range f.Children(name) {
		d = max(d, 1+f.Depth(c.Name))
	}
	return d
}

// Agent is the declared agent called name, and false when there is none.
func (f *Formation) Agent(name string) (Agent, bool) {
	i := slices.IndexFunc(f.Agents, func(a Agent) bool { return a.Name == name })
	if i < 0 {
		return Agent{}, false
	}
	return f.Agents[i], true
}

// MaxTeam is the largest team init writes: a lead and five under it, past
// which a team wants a second lead.
const MaxTeam = 6

// TeamStarter is the skein.toml `skein init --team n` writes: one team,
// its lead, builders, and from three up an e2e agent, the proof of record
// that stands in for a person's review. n is from 2 to
// MaxTeam; Starter is the team of one.
func TeamStarter(project, version, repo string, n int) []byte {
	b := fmt.Appendf(nil, `# The agents this project has, for skein. The README's "How it works" says what goes in each file.
project  = %q
skein    = %q
launcher = "tmux"
cap      = %d

[teams.core]
share = 1.0
lead  = "lead"

[agents]
`, project, version, n)
	line := func(name, kind string, lead bool) {
		to := ""
		if !lead {
			to = `, reports_to = "lead"`
		}
		b = fmt.Appendf(b, "%-9s = { kind = %q, team = \"core\"%s, repo = %q }\n", name, kind, to, repo)
	}
	line("lead", "lead", true)
	builders := n - 1
	if n >= 3 {
		builders = n - 2
	}
	for i := range builders {
		name := "builder"
		if i > 0 {
			name = fmt.Sprintf("builder-%d", i+1)
		}
		line(name, "builder", false)
	}
	if n >= 3 {
		line("e2e", "e2e", false)
	}
	return b
}
