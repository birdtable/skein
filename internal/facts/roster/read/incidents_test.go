package read

import (
	"reflect"
	"strings"
	"testing"
)

// example is 11.6's [incidents], a line apart from the roster's other keys.
const example = `project = "acme"

[incidents]
types = { guard_gap = "high", repeated_denial = "low", secret_leak = "critical", cost_runaway = "high", broken_main = "high" }
repeated_denial_after = 5
pager = "none"
`

// 11.6's example [incidents] is read whole, every type with its severity
// and line, repeated_denial_after and pager with theirs. A severity outside
// low, medium, high and critical is refused with the set and the type's
// line, and the other types are still read; so are a pager skein does not
// have, a count under 1 and a key [incidents] does not hold.
//
// What it costs when this fails: a secret leak is filed at a severity
// nobody pages on, or a typo in a severity is read as nothing and the type
// is never raised.
func TestIncidentsCfg(t *testing.T) {
	in, ok, finds, err := Incidents("skein.toml", []byte(example))
	if err != nil || !ok || len(finds) != 0 {
		t.Fatalf("the example: %v %v %v", ok, err, finds)
	}
	at := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	want := IncidentsTable{
		At: at(3),
		Types: []IncidentType{
			{"broken_main", "high", at(4)}, {"cost_runaway", "high", at(4)}, {"guard_gap", "high", at(4)},
			{"repeated_denial", "low", at(4)}, {"secret_leak", "critical", at(4)},
		},
		RepeatedDenialAfter: 5, Pager: PagerNone,
		Sources: map[string]Source{KeyTypes: at(4), KeyRepeatedDenialAfter: at(5), KeyPager: at(6)},
	}
	if !reflect.DeepEqual(in, want) {
		t.Errorf("the example:\n%+v\nwant\n%+v", in, want)
	}

	src := "[incidents]\ntypes = { guard_gap = \"high\", secret_leak = \"urgent\" }\nrepeated_denial_after = 0\npager = \"pagerduty\"\npagr = \"none\"\n"
	in, ok, finds, err = Incidents("skein.toml", []byte(src))
	if err != nil || !ok {
		t.Fatalf("a bad table: %v %v", ok, err)
	}
	if len(in.Types) != 1 || in.Types[0].Name != "guard_gap" || in.Pager != "" || in.RepeatedDenialAfter != 0 {
		t.Errorf("the bad table keeps what it can: %+v", in)
	}
	wantFinds := []Finding{
		{At: at(2), Key: "secret_leak", Text: `incidents.types.secret_leak: "urgent" is no severity: it is one of low, medium, high, critical`},
		{At: at(3), Key: KeyRepeatedDenialAfter, Text: "incidents.repeated_denial_after: a count of denials, 1 or more"},
		{At: at(4), Key: KeyPager, Text: `incidents.pager: "pagerduty" is not a pager skein has: it is "none", and nobody is paged`},
		{At: at(5), Key: "pagr", Text: "[incidents] holds no key pagr; its keys are types, repeated_denial_after, pager. Did you mean pager?"},
	}
	if !reflect.DeepEqual(finds, wantFinds) {
		t.Errorf("findings:\n%v\nwant\n%v", finds, wantFinds)
	}

	if _, ok, finds, err := Incidents("skein.toml", []byte("project = \"acme\"\n")); ok || err != nil || finds != nil {
		t.Errorf("no [incidents]: %v %v %v", ok, err, finds)
	}
	if _, _, _, err := Incidents("skein.toml", []byte("[incidents]\ntypes = {\n")); err == nil || !strings.HasPrefix(err.Error(), "skein.toml:") {
		t.Errorf("a file TOML refuses: %v", err)
	}
}
