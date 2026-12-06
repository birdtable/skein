package roster

import (
	"reflect"
	"testing"
)

// types are the named types, each written on line 2 of skein.toml, as
// facts/roster/read hands them over from an inline types table.
func types(names ...string) []IncidentType {
	out := make([]IncidentType, len(names))
	for i, n := range names {
		out[i] = IncidentType{Name: n, File: "skein.toml", Line: 2}
	}
	return out
}

// A configured incident type no detector raises is a check warning at its
// line: cost_runaway and broken_main say no detector raises them, and a type
// skein does not name says which three skein detects. The three it detects warn of nothing.
//
// What it costs when this fails: a roster counts runaway cost as an
// incident, skein never raises one, and nobody is told it is not watched.
func TestIncidentsCfg(t *testing.T) {
	got := IncidentFindings(types("broken_main", "cost_runaway", "guard_gap", "repeated_denial", "secret_leak"))
	want := []IncidentWarning{
		{Type: "broken_main", File: "skein.toml", Line: 2, Text: "incidents.types.broken_main: no detector raises broken_main; it is configured and nothing will raise it"},
		{Type: "cost_runaway", File: "skein.toml", Line: 2, Text: "incidents.types.cost_runaway: no detector raises cost_runaway; it is configured and nothing will raise it"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the example:\n%v\nwant\n%v", got, want)
	}
	if got[1].String() != "skein.toml:2: "+want[1].Text {
		t.Errorf("a warning names its file and line: %s", got[1])
	}
	got = IncidentFindings(types("guard_gap", "tea_spill"))
	want = []IncidentWarning{{Type: "tea_spill", File: "skein.toml", Line: 2, Text: "incidents.types.tea_spill: skein has no detector for tea_spill; it detects guard_gap, repeated_denial, secret_leak, so nothing will raise it"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("a type skein does not name:\n%v\nwant\n%v", got, want)
	}
	if got := IncidentFindings(types("guard_gap", "repeated_denial", "secret_leak")); len(got) != 0 {
		t.Errorf("the three skein detects: %v", got)
	}
}
