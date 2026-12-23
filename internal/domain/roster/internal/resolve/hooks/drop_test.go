package hooks

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/facts/roster/read"
)

// declared is the hooks of the file at path as the roster's reader reads
// them, shown as show at level, each at its name's line.
func declared(t *testing.T, level, path, show string) []Hook {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	hs, finds, err := read.Hooks(level, show, src)
	if err != nil || len(finds) > 0 {
		t.Fatalf("%s: %v %v", path, finds, err)
	}
	out := make([]Hook, 0, len(hs))
	for _, h := range hs {
		at := h.Sources[read.KeyName]
		out = append(out, Hook{Name: h.Name, Level: level, At: fmt.Sprintf("%s:%d", at.File, at.Line)})
	}
	return out
}

// A kind file that declares a hook of a project hook's name, to run it in
// a weaker mode or for fewer agents, is refused, naming its line and the
// project's, and the project's hook still runs as the project wrote it. A
// hook of the kind's own name is added after the project's.
//
// What it costs when this fails: a kind file drops a hook the project set
// for every agent, such as the ticket's scope check, and its agents run
// without it with nothing said.
func TestKindCannotDropHook(t *testing.T) {
	t.Parallel()
	project := declared(t, read.Project, "testdata/project.toml", "skein.toml")
	kind := declared(t, read.Kind, "testdata/drop.toml", "kinds/reviewer.toml")
	got, finds := Resolve(project, kind, nil)
	want := []Finding{
		{At: "kinds/reviewer.toml:5", Text: "hook ticket-scope is refused: skein.toml:4 declares it for every agent, and a kind file can't drop or change a hook of the fleet's; give this one a name of its own"},
		{At: "kinds/reviewer.toml:16", Text: "hook push-gate is refused: skein.toml:10 declares it for every agent, and a kind file can't drop or change a hook of the fleet's; give this one a name of its own"},
	}
	if !slices.Equal(finds, want) {
		t.Errorf("findings:\n got %v\nwant %v", finds, want)
	}
	runs := []Hook{
		{Name: "ticket-scope", Level: read.Project, At: "skein.toml:4"},
		{Name: "push-gate", Level: read.Project, At: "skein.toml:10"},
		{Name: "review-notes", Level: read.Kind, At: "kinds/reviewer.toml:11"},
	}
	if !slices.Equal(got, runs) {
		t.Errorf("the hooks that run:\n got %v\nwant %v", got, runs)
	}
}

// An agent file is held to the same: a project hook's name is refused
// there too.
//
// What it costs when this fails: what a kind file can't drop, the agent's
// own file drops.
func TestKindCannotDropHookFromAnAgentFileEither(t *testing.T) {
	t.Parallel()
	project := declared(t, read.Project, "testdata/project.toml", "skein.toml")
	agent := declared(t, read.Agent, "testdata/drop.toml", "agents/reviewer-1.toml")
	got, finds := Resolve(project, nil, agent)
	if len(finds) != 2 || finds[0].At != "agents/reviewer-1.toml:5" || finds[1].At != "agents/reviewer-1.toml:16" {
		t.Errorf("findings: %v", finds)
	}
	if len(got) != 3 || got[0].At != "skein.toml:4" || got[2].Name != "review-notes" {
		t.Errorf("the hooks that run: %v", got)
	}
}
