package record

import (
	"maps"
	"slices"
	"testing"
)

// Every table's class is chain, detail or unset (a fact), and the chain
// and the detail are the ruling's lists: only the ledger, its anchors and its tombstones are the
// chain, and only what a session did step by step ages out.
//
// What it costs when this fails: the sweep deletes a fact of a run, or
// the chain, or a table ages out that no one named as detail.
func TestOnlyTheRulingsTablesAgeOrChain(t *testing.T) {
	t.Parallel()
	by := map[Class][]string{}
	for _, tb := range Tables() {
		if !slices.Contains(Classes, tb.Class) {
			t.Errorf("table %s has class %q", tb.Name, tb.Class)
		}
		by[tb.Class] = append(by[tb.Class], tb.Name)
	}
	for class, want := range map[Class][]string{
		ClassChain:  {"anchors", "ledger", "tombstones"},
		ClassDetail: {"api_calls", "cost_lines", "events", "steps", "tool_calls"},
	} {
		if got := slices.Sorted(slices.Values(by[class])); !slices.Equal(got, want) {
			t.Errorf("class %s holds %v, want %v", class, got, want)
		}
	}
	if len(by[ClassFact]) == 0 {
		t.Errorf("no table is a fact: %v", slices.Collect(maps.Keys(by)))
	}
}
