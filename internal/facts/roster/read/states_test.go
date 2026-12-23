package read

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/formation"
)

// A roster with two states is read with every key, each with its line at
// project level, a list over several lines at the line its key starts on.
// A key a state does not hold is a finding naming its line and the nearest
// key, and leaves the state's other keys read; a repo that is not
// owner/name or *, an ask_mode that is neither record nor block, and an ask
// in a state that is not unattended, are findings too.
//
// What it costs when this fails: a state drops a key it was written with,
// ask above all, and an unattended night lets nobody reach a person, or
// lets everyone; or a typo in a key is read as nothing and nobody is told.
func TestStates(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("testdata/states.toml")
	if err != nil {
		t.Fatal(err)
	}
	states, finds, err := States("skein.toml", src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("the example: %v %v", err, finds)
	}
	at := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	want := []State{{
		Name: "building", At: at(5),
		Roles: []string{"*"}, Repos: []string{"acme/web", "acme/api"}, Unattended: false,
		Sources: map[string]Source{KeyRoles: at(6), KeyRepos: at(7), KeyUnattended: at(8)},
	}, {
		Name: "night", At: at(10),
		Roles: []string{"builder", "reviewer"}, Repos: []string{"*"}, Unattended: true, Ask: []string{"hub", "shop-lead"},
		Tell: []string{"approval"}, AskMode: "block",
		Sources: map[string]Source{KeyRoles: at(11), KeyRepos: at(12), KeyUnattended: at(13), KeyAsk: at(14), KeyTell: at(18), KeyAskMode: at(19)},
	}}
	if !reflect.DeepEqual(states, want) {
		t.Errorf("the example:\n%+v\nwant\n%+v", states, want)
	}

	if s, f, err := States("skein.toml", []byte("project = \"acme\"\n")); s != nil || f != nil || err != nil {
		t.Errorf("a roster with no [states]: %v %v %v", s, f, err)
	}

	bad := []byte(`[states.night]
roles = ["builder"]
unatended = true
repos = ["acme"]
ask_mode = "wait"

[states.day]
ask = ["hub"]
`)
	states, finds, err = States("skein.toml", bad)
	wantFinds := []Finding{
		{At: at(3), Level: "night", Key: "unatended", Text: "states.night.unatended: a state holds no key unatended; its keys are roles, repos, unattended, ask, tell, ask_mode. Did you mean unattended?"},
		{At: at(4), Level: "night", Key: KeyRepos, Text: `states.night.repos: "acme" is not owner/name or "*"`},
		{At: at(5), Level: "night", Key: KeyAskMode, Text: `states.night.ask_mode: "record" or "block"`},
		{At: at(8), Level: "day", Key: KeyAsk, Text: "states.day.ask: lists who may ask a person in an unattended state, and the state is not unattended"},
	}
	if err != nil || !reflect.DeepEqual(finds, wantFinds) {
		t.Errorf("findings:\n%v\nwant\n%v", finds, wantFinds)
	}
	if len(states) != 2 || !reflect.DeepEqual(states[0].Roles, []string{"builder"}) || states[0].Repos != nil {
		t.Errorf("a state keeps the keys it could read, and none it could not: %+v", states)
	}
	if _, f, _ := States("skein.toml", []byte("states = 3\n")); len(f) != 1 {
		t.Errorf("states that is not a table: %v", f)
	}
}

// The strict reader takes every key of a [states.<name>] the loose one,
// formation's, takes, and ask_mode's values are formation's: a key the
// roster's check reads and this reader calls unknown fails here, and so
// does a tell or ask_mode that the strict read of acme's night leaves out
// while formation reads it.
//
// What it costs when this fails: a state's tell or ask_mode is a finding
// in one place and a rule in the other, and an operator fixes a roster
// that was right.
func TestTheStrictStatesReaderKeepsTheLooseReadersKeys(t *testing.T) {
	t.Parallel()
	var loose []string
	for field := range reflect.TypeFor[formation.StateRules]().Fields() {
		if tag, _, _ := strings.Cut(field.Tag.Get("toml"), ","); tag != "" && tag != "-" {
			loose = append(loose, tag)
		}
	}
	slices.Sort(loose)
	strict := slices.Sorted(slices.Values(StateKeys()))
	if !slices.Equal(loose, strict) {
		t.Errorf("formation reads %v in a state, the strict reader %v", loose, strict)
	}
	if !slices.Equal(AskModes(), formation.AskModes()) {
		t.Errorf("ask_mode takes %v here and %v in formation", AskModes(), formation.AskModes())
	}

	src, err := os.ReadFile("testdata/states.toml")
	if err != nil {
		t.Fatal(err)
	}
	states, finds, err := States("skein.toml", src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("the example: %v %v", err, finds)
	}
	roster := "skein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n" + string(src) +
		"\n[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n" +
		"shop-lead = { kind = \"lead\", repo = \"acme/shop\", reports_to = \"hub\" }\nb = { kind = \"builder\", repo = \"acme/shop\", reports_to = \"shop-lead\" }\n" +
		"r = { kind = \"reviewer\", repo = \"acme/shop\", reports_to = \"shop-lead\" }\n"
	f, err := rostertree.ParseRoster("skein.toml", []byte(roster))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		r := f.States[s.Name]
		if !slices.Equal(s.Tell, r.Tell) || s.AskMode != r.AskMode {
			t.Errorf("states.%s: the strict read has tell %v, ask_mode %q; formation %v, %q", s.Name, s.Tell, s.AskMode, r.Tell, r.AskMode)
		}
	}
}
