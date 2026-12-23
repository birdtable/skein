package hook

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A Bash call runs the gate's entry alone, the plain entry's matcher leaving
// it out, so that entry records the step and asks the plain entry's guards
// before its own: a line the gate lets through is recorded once, as a step,
// and a pattern kill the roster denies is refused by the kill guard there,
// with the gate not asked.
//
// What it costs when this fails: a Bash call is asked twice again, each
// starting a hook process, or asked once and never recorded as a step, so
// stall and silence detection miss what an agent runs.
func TestABashCallIsAskedOnceByTheGatesEntry(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(dir, "kinds", "builder.toml")
	b, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kind, append([]byte("deny = [\"Bash(pkill -f*)\"]\n"), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func(string) (*Project, error) {
		tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: "testdata/machine.toml"})
		if err != nil {
			return nil, err
		}
		return &Project{Tree: tr}, nil
	}

	x := newFixture(t, "builder-2", "building")
	x.d.Load = load
	if code := x.run(EvPreToolUse, GuardGate, bash("ls")); code != 0 || denied(t, x) != "" {
		t.Fatalf("ls through the gate's entry: exit %d, denied %q", code, denied(t, x))
	}
	if k := x.kinds(); !slices.Equal(k, []string{"tool.before"}) {
		t.Errorf("ls through the gate's entry recorded %v, want its step once", k)
	}

	x = newFixture(t, "builder-2", "building")
	x.d.Load = load
	if code := x.run(EvPreToolUse, GuardGate, bash(`pkill -f "go test"`)); code != 0 || denied(t, x) == "" {
		t.Fatalf("a pattern kill through the gate's entry: exit %d, not denied by the kill guard", code)
	}
	if k := x.kinds(); len(k) != 2 || k[0] != "tool.before" || k[1] != "guard.decision" || x.events[1].Str("guard") != "kill" {
		t.Errorf("a pattern kill through the gate's entry recorded %v", k)
	}
}
