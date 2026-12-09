package read

// [budgets] in skein.toml: skein's own
// overhead, a run's tokens and a work item's tokens, each a limit, and
// warn_at, the share of a budget at which the lead is told, and the two
// rolling windows skein usage sums tokens over, day_window and week_window.
// A run's tokens are its calls' tokens_in, tokens_out and cache_write:
// cache_read, the rent of carrying a context, is left out, and skein usage
// shows it apart as the cache's share. per_run is an agent's ceiling: its
// tokens over day_window are held to it. A budget warns
// and never stops: stopping is a person's call, so a mode is a finding. A
// kind's file may set its own per_run and per_item
// (budget = { per_run = ..., per_item = ... }), which win over the
// project's for its agents.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/retain"
)

// The budgets, as [budgets] names them, warn_at, and the kind file's key.
const (
	KeySkeinOverhead = "skein_overhead"
	KeyPerRun        = "per_run"
	KeyPerItem       = "per_item"
	KeyWarnAt        = "warn_at"
	KeyDayWindow     = "day_window"
	KeyWeekWindow    = "week_window"
	KeyBudget        = "budget"
)

// BudgetKeys are the keys [budgets] may hold; any other is a finding.
func BudgetKeys() []string {
	return []string{KeySkeinOverhead, KeyPerRun, KeyPerItem, KeyWarnAt, KeyDayWindow, KeyWeekWindow}
}

// KindBudgetKeys are the keys a kind file's budget may hold.
func KindBudgetKeys() []string { return []string{KeyPerRun, KeyPerItem} }

// NoMode is why a budget's mode is a finding: a budget warns, never stops.
const NoMode = "a budget warns and never stops: stopping is a person's call, so take mode out"

// A Limit is one budget: its limit and where it was written. For
// skein_overhead, TokensShare and HookMsP99 are the limits; for per_run and
// per_item, Tokens.
type Limit struct {
	Tokens      int64
	TokensShare float64
	HookMsP99   int
	At          Source
}

// A BudgetsTable is what one file sets: each budget by its key, warn_at, a
// percent, and the day's and the week's windows, each 0 where the file
// leaves it out. A key the file leaves out is absent.
type BudgetsTable struct {
	Limits                map[string]Limit
	WarnAt                int
	DayWindow, WeekWindow time.Duration
}

// Budgets reads src, the file shown as show at level: skein.toml's
// [budgets] at project level, a kind file's budget = { per_run = ...,
// per_item = ... } at kind level. A file TOML cannot parse is an error naming its line; a key,
// or a value of the wrong shape, is a finding and the budget is left out.
func Budgets(level, show string, src []byte) (BudgetsTable, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return BudgetsTable{}, nil, err
	}
	table, keys := "budgets", BudgetKeys()
	if level != Project {
		table, keys = KeyBudget, KindBudgetKeys()
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: level, File: show, Line: lineOf(lines, path)} }
	out := BudgetsTable{Limits: map[string]Limit{}}
	raw, ok := m[table]
	if !ok {
		return out, nil, nil
	}
	t, ok := raw.(map[string]any)
	if !ok {
		return out, []Finding{{At: at(table), Key: table, Text: table + " is a table of budgets, each a limit"}}, nil
	}
	var finds []Finding
	for _, k := range slices.Sorted(maps.Keys(t)) {
		path := table + "." + k
		if !slices.Contains(keys, k) {
			why := fmt.Sprintf("%s holds no key %s; its keys are %s", table, k, strings.Join(keys, ", "))
			if near := nearest.Name(k, keys); near != "" {
				why += fmt.Sprintf(". Did you mean %s?", near)
			}
			finds = append(finds, Finding{At: at(path), Key: k, Text: why})
			continue
		}
		if k == KeyWarnAt {
			n, ok := t[k].(int64)
			if !ok || n < 1 || n > 100 {
				finds = append(finds, Finding{At: at(path), Key: k, Text: path + ": warn_at is a percent of a budget, 1 to 100, such as 80"})
				continue
			}
			out.WarnAt = int(n)
			continue
		}
		if k == KeyDayWindow || k == KeyWeekWindow {
			d, ok := windowOf(t[k])
			if !ok {
				finds = append(finds, Finding{At: at(path), Key: k, Text: path + ": a window is a length above 0, such as \"24h\" or \"7d\""})
				continue
			}
			if k == KeyDayWindow {
				out.DayWindow = d
			} else {
				out.WeekWindow = d
			}
			continue
		}
		l, why := limitOf(k, t[k], path, at)
		if why != "" {
			finds = append(finds, Finding{At: at(path), Key: k, Text: path + ": " + why})
			continue
		}
		out.Limits[k] = l
	}
	slices.SortStableFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

// windowOf reads a window: Go's duration ("24h", "90m") or whole days
// ("7d"), above 0.
func windowOf(v any) (time.Duration, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	if d, err := time.ParseDuration(s); err == nil {
		return d, d > 0
	}
	if !strings.HasSuffix(s, "d") {
		return 0, false
	}
	d, err := retain.ParseSpan(s)
	return d, err == nil
}

// limitOf reads one budget's inline table, and says why when it can't.
func limitOf(key string, v any, path string, at func(string) Source) (Limit, string) {
	t, ok := v.(map[string]any)
	if !ok {
		return Limit{}, "a table such as { tokens = 500_000 }"
	}
	l := Limit{At: at(path)}
	for _, k := range slices.Sorted(maps.Keys(t)) {
		val := t[k]
		switch {
		case k == "mode":
			return Limit{}, NoMode
		case key == KeySkeinOverhead && k == "tokens_share":
			f, ok := val.(float64)
			if !ok || f <= 0 || f > 1 {
				return Limit{}, "tokens_share is a share of the fleet's tokens, over 0 and at most 1, such as 0.03"
			}
			l.TokensShare = f
		case key == KeySkeinOverhead && k == "hook_ms_p99":
			n, ok := val.(int64)
			if !ok || n < 1 {
				return Limit{}, "hook_ms_p99 is milliseconds, 1 or more"
			}
			l.HookMsP99 = int(n)
		case key != KeySkeinOverhead && k == "tokens":
			n, ok := val.(int64)
			if !ok || n < 1 {
				return Limit{}, "tokens is a count, 1 or more"
			}
			l.Tokens = n
		default:
			if key == KeySkeinOverhead {
				return Limit{}, fmt.Sprintf("a budget of skein's own holds tokens_share and hook_ms_p99, not %s", k)
			}
			return Limit{}, fmt.Sprintf("a budget holds tokens, not %s", k)
		}
	}
	return l, ""
}

// ResolveBudgets is an agent's budgets, from its files broadest first
// (project, then kind): a budget the narrower file sets wins whole, and so
// do a warn_at and a window.
func ResolveBudgets(files ...BudgetsTable) BudgetsTable {
	out := BudgetsTable{Limits: map[string]Limit{}}
	for _, f := range files {
		maps.Copy(out.Limits, f.Limits)
		if f.WarnAt > 0 {
			out.WarnAt = f.WarnAt
		}
		if f.DayWindow > 0 {
			out.DayWindow = f.DayWindow
		}
		if f.WeekWindow > 0 {
			out.WeekWindow = f.WeekWindow
		}
	}
	return out
}
