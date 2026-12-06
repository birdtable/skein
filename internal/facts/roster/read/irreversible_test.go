package read

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// irreversibleToml gates two lines, one a line each, and lets a held push
// carry the docs, beside a rule.
const irreversibleToml = `cap = 4

[rules.irreversible]
tags = [
  "bash:git push*",
  'bash:gh release create *',
]
allow_paths = ["docs/**"]

[rules.no_force]
deny = ["Bash(git push --force *)"]
`

// A roster's [rules.irreversible] tags are its gated lines, each with its
// line, and its allow_paths the paths a held push may carry; an absent or
// empty table gates nothing. The old [gate] commands and allow_paths are
// refused, once each, at their lines, naming the key to write, and never
// read as tags; [gate]'s other keys are not this reader's. A table, a key
// or an entry of the wrong shape is a finding, and the rules reader leaves
// the table to this one.
//
// What it costs when this fails: a roster with no table has its pushes held
// by a default no file wrote, or an old roster's gate goes on working from
// keys skein says it no longer reads, or a refusal cannot say where to edit.
func TestIrreversibleTags(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"cap = 4\n", "cap = 4\n\n[rules.irreversible]\n"} {
		got, finds, err := Irreversible(Project, "skein.toml", []byte(src))
		if err != nil || len(finds) != 0 || len(got.Tags) != 0 || len(got.AllowPaths) != 0 {
			t.Errorf("%q reads %+v, %v, %v: want nothing gated", src, got, finds, err)
		}
	}

	got, finds, err := Irreversible(Project, "skein.toml", []byte(irreversibleToml))
	if err != nil || len(finds) != 0 {
		t.Fatalf("the table: %v %v", err, finds)
	}
	p := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	want := Irreversibles{
		Tags:       []Gated{{Value: "bash:git push*", At: p(5)}, {Value: "bash:gh release create *", At: p(6)}},
		AllowPaths: []Gated{{Value: "docs/**", At: p(8)}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the table reads\n%+v\nwant\n%+v", got, want)
	}

	legacy, err := os.ReadFile("testdata/gate-legacy.toml")
	if err != nil {
		t.Fatal(err)
	}
	old, finds, err := Irreversible(Project, "skein.toml", legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(old.Tags) != 0 || len(old.AllowPaths) != 0 {
		t.Errorf("the old [gate] keys were read: %+v", old)
	}
	wantFinds := []string{
		"skein.toml:6: [gate] commands is not read: write it as [rules.irreversible] tags",
		"skein.toml:7: [gate] allow_paths is not read: write it as [rules.irreversible] allow_paths",
	}
	var said []string
	for _, f := range finds {
		said = append(said, f.String())
	}
	if !reflect.DeepEqual(said, wantFinds) {
		t.Errorf("the old [gate] keys are refused as\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(wantFinds, "\n"))
	}

	bad := "[rules.irreversible]\ntags = \"git push\"\nallow_paths = [\"docs/**\", 3]\nwhen = \"always\"\n"
	got, finds, err = Irreversible(Kind, "kinds/builder.toml", []byte(bad))
	if err != nil || len(got.Tags) != 0 || !reflect.DeepEqual(got.AllowPaths, []Gated{{Value: "docs/**", At: Source{Level: Kind, File: "kinds/builder.toml", Line: 3}}}) {
		t.Errorf("the wrong shapes read %+v, %v", got, err)
	}
	keys := map[string]int{}
	for _, f := range finds {
		keys[f.Key] = f.At.Line
	}
	if len(finds) != 3 || keys["irreversible.tags"] != 2 || keys["irreversible.allow_paths"] != 3 || keys["irreversible.when"] != 4 {
		t.Errorf("the wrong shapes say %v", finds)
	}
	if _, finds, _ := Irreversible(Project, "skein.toml", []byte("[rules]\nirreversible = 1\n")); len(finds) != 1 || finds[0].At.Line != 2 {
		t.Errorf("a key where the table goes says %v", finds)
	}

	rules, finds, err := Rules(Project, "skein.toml", []byte(irreversibleToml))
	if err != nil || len(finds) != 0 || len(rules) != 1 || rules[0].Key != "no_force" {
		t.Errorf("the rules reader read the table as a rule: %+v %v %v", rules, finds, err)
	}
}
