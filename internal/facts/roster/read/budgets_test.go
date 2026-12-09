package read

import (
	"os"
	"reflect"
	"testing"
	"time"
)

// The 11.6 example [budgets] is read with each budget's limit and line, and
// warn_at; a kind's per_run and per_item win over the project's whole, and
// the project's warn_at stands. A mode is a finding, since a budget warns and
// never stops, and so is skein_overhead, which v0.4.0 removed; a key or a
// limit of the wrong shape is a finding too.
//
// What it costs when this fails: a budget stops an agent nobody asked to
// stop, or a reviewer kind's small budget is lost under the project's.
func TestBudgetsCfg(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("testdata/budgets.toml")
	if err != nil {
		t.Fatal(err)
	}
	project, finds, err := Budgets(Project, "skein.toml", src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("the example: %v %v", err, finds)
	}
	p := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	want := BudgetsTable{WarnAt: 90, DayWindow: 12 * time.Hour, WeekWindow: 7 * 24 * time.Hour, Limits: map[string]Limit{
		KeyPerRun:  {Tokens: 2_000_000, At: p(6)},
		KeyPerItem: {Tokens: 500_000, At: p(7)},
	}}
	if !reflect.DeepEqual(project, want) {
		t.Errorf("the example:\n%+v\nwant\n%+v", project, want)
	}

	kind, finds, err := Budgets("kind", "kinds/reviewer.toml", []byte("model = \"opus\"\nbudget = { per_run = { tokens = 300_000 }, per_item = { tokens = 100_000 } }\n"))
	if err != nil || len(finds) != 0 {
		t.Fatalf("the kind: %v %v", err, finds)
	}
	k := Source{Level: "kind", File: "kinds/reviewer.toml", Line: 2}
	got := ResolveBudgets(project, kind)
	if got.Limits[KeyPerItem] != (Limit{Tokens: 100_000, At: k}) || got.Limits[KeyPerRun] != (Limit{Tokens: 300_000, At: k}) ||
		got.WarnAt != 90 {
		t.Errorf("a kind's budgets over the project's:\n%+v", got)
	}
	if got := ResolveBudgets(project, BudgetsTable{}); !reflect.DeepEqual(got, want) {
		t.Errorf("a kind with no budget keeps the project's:\n%+v", got)
	}

	_, finds, err = Budgets(Project, "skein.toml", []byte("[budgets]\nper_runn = { tokens = 10 }\nper_item = { tokens = 0 }\nper_run = { tokens = 10, mode = \"refuse\" }\nwarn_at = 120\nday_window = \"0h\"\nweek_window = \"a week\"\n"))
	wantFinds := []Finding{
		{At: p(2), Key: "per_runn", Text: "budgets holds no key per_runn; its keys are per_run, per_item, warn_at, day_window, week_window. Did you mean per_run?"},
		{At: p(3), Key: KeyPerItem, Text: "budgets.per_item: tokens is a count, 1 or more"},
		{At: p(4), Key: KeyPerRun, Text: "budgets.per_run: " + NoMode},
		{At: p(5), Key: KeyWarnAt, Text: "budgets.warn_at: warn_at is a percent of a budget, 1 to 100, such as 80"},
		{At: p(6), Key: KeyDayWindow, Text: "budgets.day_window: a window is a length above 0, such as \"24h\" or \"7d\""},
		{At: p(7), Key: KeyWeekWindow, Text: "budgets.week_window: a window is a length above 0, such as \"24h\" or \"7d\""},
	}
	if err != nil || !reflect.DeepEqual(finds, wantFinds) {
		t.Errorf("findings:\n%v\nwant\n%v", finds, wantFinds)
	}
	if _, finds, _ := Budgets(Project, "skein.toml", []byte("[budgets]\nskein_overhead = { tokens_share = 0.03 }\n")); len(finds) != 1 || finds[0].Text != Removed || finds[0].At != p(2) {
		t.Errorf("skein_overhead: %v, want %q at line 2", finds, Removed)
	}
	if _, finds, _ := Budgets("kind", "kinds/reviewer.toml", []byte("budget = { warn_at = 50 }\n")); len(finds) != 1 {
		t.Errorf("a kind sets per_run and per_item only: %v", finds)
	}
}
