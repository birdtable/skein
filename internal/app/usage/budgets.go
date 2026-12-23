package usage

// [budgets] in skein.toml and a kind file's budget, read through
// facts/roster/read from the files config's load read: an agent's budgets
// are its kind's over the project's, and each finding is check's to refuse.

import (
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/budget"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/read"
)

// Budgets is the budgets of an agent of kind in t: its kind file's per_run
// and per_item over the project's [budgets], and warn_at. A budget no file
// sets is absent: none, never 0. unread is why a file's budgets could not be
// read, its first finding, "" when every file read: an unread budget is
// unread, never none (R5).
func Budgets(t *domainroster.Tree, kind string) (b read.BudgetsTable, unread string) {
	var files []read.BudgetsTable
	take := func(level, show string, raw []byte) {
		got, finds, err := read.Budgets(level, show, raw)
		switch {
		case err != nil:
			unread = err.Error()
		case len(finds) > 0:
			unread = fmt.Sprintf("%s:%d: %s", finds[0].At.File, finds[0].At.Line, finds[0].Text)
		default:
			files = append(files, got)
		}
	}
	if show, raw, ok := t.ProjectFile(); ok {
		take(read.Project, show, raw)
	}
	if show, raw, ok := t.KindFile(kind); ok {
		take(read.Kind, show, raw)
	}
	return read.ResolveBudgets(files...), unread
}

// Windows is the day's and the week's rolling windows b sets, each
// domain/budget's default where b leaves it out.
func Windows(b read.BudgetsTable) (day, week time.Duration) {
	day, week = b.DayWindow, b.WeekWindow
	if day <= 0 {
		day = budget.DayWindow
	}
	if week <= 0 {
		week = budget.WeekWindow
	}
	return day, week
}

// BudgetFindings is each finding in t's [budgets] and its kind files'
// budgets, at its file and line: a mode, a key or a limit of the wrong
// shape. check refuses each.
func BudgetFindings(t *domainroster.Tree) []string {
	var out []string
	add := func(level, show string, raw []byte) {
		_, finds, err := read.Budgets(level, show, raw)
		if err != nil {
			out = append(out, err.Error())
		}
		for _, f := range finds {
			out = append(out, fmt.Sprintf("%s:%d: %s", f.At.File, f.At.Line, f.Text))
		}
	}
	if show, raw, ok := t.ProjectFile(); ok {
		add(read.Project, show, raw)
	}
	kinds := t.KindFiles()
	slices.Sort(kinds)
	for _, k := range kinds {
		show, raw, _ := t.KindFile(k)
		add(read.Kind, show, raw)
	}
	return out
}
