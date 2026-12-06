package read

import (
	"os"
	"reflect"
	"testing"
)

// A roster with two states is read with all four keys, each with its line
// at project level, a list over several lines at the line its key starts
// on. A fifth key is a finding naming its line and the nearest key, and
// leaves the state's other keys read; a repo that is not owner/name or *,
// and an ask in a state that is not unattended, are findings too.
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
		Sources: map[string]Source{KeyRoles: at(11), KeyRepos: at(12), KeyUnattended: at(13), KeyAsk: at(14)},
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

[states.day]
ask = ["hub"]
`)
	states, finds, err = States("skein.toml", bad)
	wantFinds := []Finding{
		{At: at(3), Level: "night", Key: "unatended", Text: "states.night.unatended: a state holds no key unatended; its keys are roles, repos, unattended, ask. Did you mean unattended?"},
		{At: at(4), Level: "night", Key: KeyRepos, Text: `states.night.repos: "acme" is not owner/name or "*"`},
		{At: at(7), Level: "day", Key: KeyAsk, Text: "states.day.ask: lists who may ask a person in an unattended state, and the state is not unattended"},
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
