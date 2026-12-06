package roster

import (
	"reflect"
	"testing"
)

// A budget whose mode is neither warn nor refuse is refused with the pair
// named, at its line; warn and refuse pass.
//
// What it costs when this fails: mode = "stop" is read as warn, and a
// budget the roster meant to stop starts only tells the lead.
func TestBudgetsFindings(t *testing.T) {
	got := BudgetsFindings([]BudgetMode{
		{Key: "per_run", Mode: "refuse", File: "skein.toml", Line: 7},
		{Key: "per_item", Mode: "warn", File: "skein.toml", Line: 8},
		{Key: "skein_overhead", Mode: "stop", File: "skein.toml", Line: 6},
		{Key: "per_item", Mode: "Refuse", File: "kinds/reviewer.toml", Line: 2},
	})
	want := []BudgetFinding{
		{Key: "skein_overhead", File: "skein.toml", Line: 6, Text: `budgets.skein_overhead.mode: "stop" is not a mode: it is warn or refuse`},
		{Key: "per_item", File: "kinds/reviewer.toml", Line: 2, Text: `budgets.per_item.mode: "Refuse" is not a mode: it is warn or refuse`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings:\n%v\nwant\n%v", got, want)
	}
	if got[0].String() != "skein.toml:6: "+want[0].Text {
		t.Errorf("a finding names its file and line: %s", got[0])
	}
}
