package read

import (
	"os"
	"reflect"
	"testing"
)

// The 11.6 example [budgets] is read with each budget's limit and line; a
// budget that names no mode is warn, and one that says refuse keeps it with
// its line; a kind's per_item wins over the project's whole, and the
// project's other budgets stand. A mode the domain will refuse is kept as
// written; a key or a limit of the wrong shape is a finding.
//
// What it costs when this fails: a budget written without a mode refuses
// starts, or a reviewer kind's small per_item is lost under the project's.
func TestBudgetsCfg(t *testing.T) {
	src, err := os.ReadFile("testdata/budgets.toml")
	if err != nil {
		t.Fatal(err)
	}
	project, finds, err := Budgets(Project, "skein.toml", src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("the example: %v %v", err, finds)
	}
	p := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	want := BudgetsTable{
		KeySkeinOverhead: {TokensShare: 0.03, HookMsP99: 300, Mode: ModeWarn, At: p(6)},
		KeyPerRun:        {Tokens: 2_000_000, Mode: "refuse", At: p(7), ModeAt: p(7)},
		KeyPerItem:       {Tokens: 500_000, Mode: ModeWarn, At: p(8)},
	}
	if !reflect.DeepEqual(project, want) {
		t.Errorf("the example:\n%+v\nwant\n%+v", project, want)
	}

	kind, finds, err := Budgets("kind", "kinds/reviewer.toml", []byte("model = \"opus\"\nbudget = { per_item = { tokens = 100_000, mode = \"refuse\" } }\n"))
	if err != nil || len(finds) != 0 {
		t.Fatalf("the kind: %v %v", err, finds)
	}
	k := Source{Level: "kind", File: "kinds/reviewer.toml", Line: 2}
	got := ResolveBudgets(project, kind)
	if got[KeyPerItem] != (Limit{Tokens: 100_000, Mode: "refuse", At: k, ModeAt: k}) || got[KeyPerRun] != want[KeyPerRun] || got[KeySkeinOverhead] != want[KeySkeinOverhead] {
		t.Errorf("a kind's per_item over the project's:\n%+v", got)
	}
	if got := ResolveBudgets(project, BudgetsTable{}); !reflect.DeepEqual(got, want) {
		t.Errorf("a kind with no budget keeps the project's:\n%+v", got)
	}

	stop, finds, err := Budgets(Project, "skein.toml", []byte("[budgets]\nper_run = { tokens = 10, mode = \"stop\" }\n"))
	if err != nil || len(finds) != 0 || stop[KeyPerRun].Mode != "stop" || stop[KeyPerRun].ModeAt.Line != 2 {
		t.Errorf("a mode the domain judges is kept as written: %+v %v %v", stop, finds, err)
	}
	_, finds, err = Budgets(Project, "skein.toml", []byte("[budgets]\nper_runn = { tokens = 10 }\nper_item = { tokens = 0 }\n"))
	wantFinds := []Finding{
		{At: p(2), Key: "per_runn", Text: "budgets holds no key per_runn; its keys are skein_overhead, per_run, per_item. Did you mean per_run?"},
		{At: p(3), Key: KeyPerItem, Text: "budgets.per_item: tokens is a count, 1 or more"},
	}
	if err != nil || !reflect.DeepEqual(finds, wantFinds) {
		t.Errorf("findings:\n%v\nwant\n%v", finds, wantFinds)
	}
	if _, finds, _ := Budgets("kind", "kinds/reviewer.toml", []byte("budget = { per_run = { tokens = 10 } }\n")); len(finds) != 1 {
		t.Errorf("a kind sets per_item only: %v", finds)
	}
}
