package read

import (
	"reflect"
	"strings"
	"testing"
)

// protectedToml names two paths of its own, one a line each, beside a rule.
const protectedToml = `cap = 4

[rules.protected_paths]
paths = [
  "secrets/**",
  'scripts/hooks/**',
]

[rules.no_force]
deny = ["Bash(git push --force *)"]
`

// An absent table reads as empty, and the resolver adds the two defaults,
// the skein folder and the hooks, which no file writes (ruling 52); a named
// list is read with each path's line, a kind's paths add to the project's
// and none takes one away, and a path twice is kept where it was first
// written. A table or a path of the wrong shape is a finding, and the rules
// reader leaves the table to this one.
//
// What it costs when this fails: a roster with no table protects nothing,
// or protects a path no file named, or a protected path's refusal cannot
// say where it was written.
func TestProtectedPaths(t *testing.T) {
	t.Parallel()
	empty, finds, err := Protected(Project, "skein.toml", []byte("cap = 4\n"))
	if err != nil || len(finds) != 0 || len(empty) != 0 {
		t.Fatalf("an empty roster reads %v, %v, %v: want no paths, the defaults being the resolver's", empty, finds, err)
	}
	defaults := []ProtectedPath{{Path: ProtectedSkein, Default: true}, {Path: ProtectedHooks, Default: true}}
	if got := ResolveProtected(empty); !reflect.DeepEqual(got, defaults) {
		t.Errorf("the empty roster resolves to %+v, want the two defaults %+v", got, defaults)
	}

	project, finds, err := Protected(Project, "skein.toml", []byte(protectedToml))
	if err != nil || len(finds) != 0 {
		t.Fatalf("the named list: %v %v", err, finds)
	}
	p := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	want := []ProtectedPath{{Path: "secrets/**", At: p(5)}, {Path: "scripts/hooks/**", At: p(6)}}
	if !reflect.DeepEqual(project, want) {
		t.Errorf("the named list reads\n%+v\nwant\n%+v", project, want)
	}
	kind, finds, err := Protected(Kind, "kinds/builder.toml", []byte("[rules.protected_paths]\npaths = [\"gate/**\", \"secrets/**\"]\n"))
	if err != nil || len(finds) != 0 {
		t.Fatalf("the kind's list: %v %v", err, finds)
	}
	k := Source{Level: Kind, File: "kinds/builder.toml", Line: 2}
	all := append(append(append([]ProtectedPath{}, defaults...), want...), ProtectedPath{Path: "gate/**", At: k})
	if got := ResolveProtected(project, kind); !reflect.DeepEqual(got, all) {
		t.Errorf("project then kind resolve to\n%+v\nwant\n%+v", got, all)
	}

	rules, finds, err := Rules(Project, "skein.toml", []byte(protectedToml))
	if err != nil || len(finds) != 0 || len(rules) != 1 || rules[0].Key != "no_force" {
		t.Errorf("Rules reads the protected paths as a rule: %+v %v %v", rules, finds, err)
	}

	for _, c := range []struct{ name, src, why string }{
		{"not a table", "[rules]\nprotected_paths = [\"secrets/**\"]\n", "rules.protected_paths is a table"},
		{"paths not a list", "[rules.protected_paths]\npaths = \"secrets/**\"\n", "rules.protected_paths.paths is a list of paths"},
		{"a path not a string", "[rules.protected_paths]\npaths = [3]\n", "rules.protected_paths.paths: 3 is not a path"},
		{"an empty path", "[rules.protected_paths]\npaths = [\"\"]\n", "rules.protected_paths.paths:  is not a path"},
		{"a key it lacks", "[rules.protected_paths]\nglobs = [\"secrets/**\"]\n", "rules.protected_paths holds paths, not globs"},
	} {
		got, finds, err := Protected(Project, "skein.toml", []byte(c.src))
		if err != nil || len(got) != 0 || len(finds) != 1 || !strings.HasPrefix(finds[0].Text, c.why) {
			t.Errorf("%s: %+v %+v %v, want one finding starting %q", c.name, got, finds, err, c.why)
		}
	}
}
