package read

import (
	"os"
	"reflect"
	"testing"
)

func autonomyOf(t *testing.T, level, show, src string) Autonomy {
	t.Helper()
	a, finds, err := AutonomyOf(level, show, []byte(src))
	if err != nil || len(finds) != 0 {
		t.Fatalf("%s: %v %v", show, err, finds)
	}
	return a
}

// A kind's autonomy wins over the project's for its agents, each with the
// line that named it; a kind that names none leaves the project's; and a
// roster that names none anywhere runs at the base level, which asks for
// everything. A name the roster's levels lack is a finding at its line,
// and a value that is no name reads as the base level, the
// strictest when unsaid.
//
// What it costs when this fails: a reviewer kind set to supervised runs
// at the builders' trusted level, or a roster that never chose a level is
// read as trusting more than the base level.
func TestAutonomy(t *testing.T) {
	project := autonomyOf(t, "project", "skein.toml", "project = \"acme\"\nautonomy = \"trusted\"\n")
	reviewer := autonomyOf(t, "kind", "kinds/reviewer.toml", "model = \"opus\"\n\nautonomy = \"supervised\"\n")
	builder := autonomyOf(t, "kind", "kinds/builder.toml", "model = \"sonnet\"\n")
	none := autonomyOf(t, "project", "skein.toml", "project = \"acme\"\n")

	base := Autonomy{Level: BaseLevel, Base: true}
	for _, c := range []struct {
		name  string
		files []Autonomy
		want  Autonomy
	}{
		{"the kind wins", []Autonomy{project, reviewer}, Autonomy{Level: "supervised", At: Source{Level: "kind", File: "kinds/reviewer.toml", Line: 3}}},
		{"a kind with none keeps the project's", []Autonomy{project, builder}, Autonomy{Level: "trusted", At: Source{Level: "project", File: "skein.toml", Line: 2}}},
		{"a kind alone", []Autonomy{none, reviewer}, reviewer},
		{"none anywhere is the base level", []Autonomy{none, builder}, base},
		{"no files at all", nil, base},
	} {
		if got := ResolveAutonomy(c.files...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}

	src, err := os.ReadFile("testdata/levels.toml")
	if err != nil {
		t.Fatal(err)
	}
	levels, _, err := Levels("skein.toml", src)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []Autonomy{project, reviewer, base} {
		if f := CheckAutonomy(a, levels); f != nil {
			t.Errorf("%s names a level the roster holds: %v", a.Level, f)
		}
	}
	typo := autonomyOf(t, "kind", "kinds/reviewer.toml", "autonomy = \"trustd\"\n")
	want := []Finding{{At: Source{Level: "kind", File: "kinds/reviewer.toml", Line: 1}, Key: KeyAutonomy, Text: `autonomy: "trustd" is not one of the roster's levels. Did you mean trusted?`}}
	if got := CheckAutonomy(typo, levels); !reflect.DeepEqual(got, want) {
		t.Errorf("a level the roster lacks: %v, want %v", got, want)
	}

	a, finds, err := AutonomyOf("project", "skein.toml", []byte("autonomy = 3\n"))
	if err != nil || !a.Base || len(finds) != 1 || finds[0].At.Line != 1 {
		t.Errorf("a value that is no name: %+v %v %v", a, finds, err)
	}
}
