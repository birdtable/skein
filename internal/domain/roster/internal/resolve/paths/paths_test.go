package paths

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/roster/read"
)

// written is [rules.protected_paths] of src as the roster's reader reads
// it, shown as show at level, each path at its own line.
func written(t *testing.T, level, show, src string) []Path {
	t.Helper()
	ps, finds, err := read.Protected(level, show, []byte(src))
	if err != nil || len(finds) > 0 {
		t.Fatalf("%s: %v %v", show, finds, err)
	}
	out := make([]Path, 0, len(ps))
	for _, p := range ps {
		out = append(out, Path{Glob: p.Path, Level: level, At: fmt.Sprintf("%s:%d", p.At.File, p.At.Line)})
	}
	return out
}

// defaults are the roster's own, as read names them once.
var defaults = []string{read.ProtectedSkein, read.ProtectedHooks} //nolint:gochecknoglobals // the tests' one list

func globs(ps []Path) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Glob)
	}
	return out
}

const project = `[rules.protected_paths]
paths = [
  "secrets/**",
  "scripts/gates/**",
]
`

// A kind file that lists fewer paths than the project leaves the project's
// in force, beside the defaults, and adds its own; an agent's adds again.
//
// What it costs when this fails: a kind file's short list lifts the
// project's protection, and its agents write to secrets/ under an allow
// the project never meant to reach it.
func TestAShorterKindListLeavesTheProjectsPaths(t *testing.T) {
	t.Parallel()
	got, finds := Resolve(defaults,
		written(t, Project, "skein.toml", project),
		written(t, Kind, "kinds/builder.toml", "[rules.protected_paths]\npaths = [\"secrets/**\", \"site/**\"]\n"),
		written(t, Agent, "agents/builder-2.toml", "[rules.protected_paths]\npaths = [\"e2e/**\"]\n"))
	want := []string{"skein/**", "hooks/**", "secrets/**", "scripts/gates/**", "site/**", "e2e/**"}
	if len(finds) > 0 || !slices.Equal(globs(got), want) {
		t.Fatalf("protected %v (%v), want %v", globs(got), finds, want)
	}
	if got[2].At != "skein.toml:3" || !got[0].Default {
		t.Errorf("secrets/** is told at %q, want skein.toml:3, the project's own line; skein/** a default: %+v", got[2].At, got[0])
	}
}

// A path written to take one out is refused with its line, whether a
// default, a project path a kind file tries to drop, or one nobody wrote,
// and every path it named stays protected.
//
// What it costs when this fails: an agent file writes "!hooks/**" and its
// agent edits skein's own hooks, the guard that holds it, with nothing said.
func TestTakingAProtectedPathOutIsRefusedWithItsLine(t *testing.T) {
	t.Parallel()
	got, finds := Resolve(defaults,
		written(t, Project, "skein.toml", project),
		written(t, Kind, "kinds/builder.toml", "[rules.protected_paths]\npaths = [\"!secrets/**\"]\n"),
		written(t, Agent, "agents/builder-2.toml", "[rules.protected_paths]\npaths = [\n  \"e2e/**\",\n  \"!hooks/**\",\n  \"!tmp/**\",\n]\n"))
	if want := []string{"skein/**", "hooks/**", "secrets/**", "scripts/gates/**", "e2e/**"}; !slices.Equal(globs(got), want) {
		t.Errorf("protected %v, want %v", globs(got), want)
	}
	wants := []struct{ at, says string }{
		{"kinds/builder.toml:2", "!secrets/** is refused: project protects it at skein.toml:3"},
		{"agents/builder-2.toml:4", "!hooks/** is refused: hooks/** is protected on every roster"},
		{"agents/builder-2.toml:5", "!tmp/** is refused: protected paths only add up"},
	}
	if len(finds) != len(wants) {
		t.Fatalf("%d refused, want %d: %v", len(finds), len(wants), finds)
	}
	for i, w := range wants {
		if finds[i].At != w.at || !strings.Contains(finds[i].Text, w.says) {
			t.Errorf("refusal %d is %q, want %s: %q", i, finds[i], w.at, w.says)
		}
	}
}
