package read

// [budgets] in skein.toml: skein's own
// overhead, a run's tokens and a work item's tokens, each a limit and a
// mode. The mode is warn unless the key says otherwise; whether what it says
// is a mode is the domain's to judge, so the reader keeps the word as
// written. A kind's file may set its own per_item (budget = { per_item = ... }),
// which wins over the project's for its agents.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The budgets, as [budgets] names them, and the kind file's key.
const (
	KeySkeinOverhead = "skein_overhead"
	KeyPerRun        = "per_run"
	KeyPerItem       = "per_item"
	KeyBudget        = "budget"
)

// BudgetKeys are the keys [budgets] may hold; any other is a finding.
var BudgetKeys = []string{KeySkeinOverhead, KeyPerRun, KeyPerItem}

// ModeWarn is the mode of a budget that names none.
const ModeWarn = "warn"

// A Limit is one budget: its limit, its mode as written (ModeWarn when the
// key names none) and where it was written. For skein_overhead, TokensShare
// and HookMsP99 are the limits; for per_run and per_item, Tokens.
type Limit struct {
	Tokens      int64
	TokensShare float64
	HookMsP99   int
	Mode        string
	// ModeAt is where the mode was written; the zero Source when the key
	// names none and the mode is ModeWarn.
	At, ModeAt Source
}

// A BudgetsTable is what one file sets: each budget by its key. A key the
// file leaves out is absent.
type BudgetsTable map[string]Limit

// Budgets reads src, the file shown as show at level: skein.toml's
// [budgets] at project level, a kind file's budget = { per_item = ... } at
// kind level. A file TOML cannot parse is an error naming its line; a key,
// or a value of the wrong shape, is a finding and the budget is left out.
func Budgets(level, show string, src []byte) (BudgetsTable, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	table, keys := "budgets", BudgetKeys
	if level != Project {
		table, keys = KeyBudget, []string{KeyPerItem}
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: level, File: show, Line: lineOf(lines, path)} }
	raw, ok := m[table]
	if !ok {
		return BudgetsTable{}, nil, nil
	}
	t, ok := raw.(map[string]any)
	if !ok {
		return nil, []Finding{{At: at(table), Key: table, Text: table + " is a table of budgets, each a limit and a mode"}}, nil
	}
	out := BudgetsTable{}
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
		l, why := limitOf(k, t[k], path, at)
		if why != "" {
			finds = append(finds, Finding{At: at(path), Key: k, Text: path + ": " + why})
			continue
		}
		out[k] = l
	}
	slices.SortStableFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

// limitOf reads one budget's inline table, and says why when it can't.
func limitOf(key string, v any, path string, at func(string) Source) (Limit, string) {
	t, ok := v.(map[string]any)
	if !ok {
		return Limit{}, "a table such as { tokens = 500_000, mode = \"warn\" }"
	}
	l := Limit{Mode: ModeWarn, At: at(path)}
	for _, k := range slices.Sorted(maps.Keys(t)) {
		val := t[k]
		switch {
		case k == "mode":
			s, ok := val.(string)
			if !ok {
				return Limit{}, "mode is a word in quotes, warn or refuse"
			}
			l.Mode, l.ModeAt = s, at(path+".mode")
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
				return Limit{}, fmt.Sprintf("a budget of skein's own holds tokens_share, hook_ms_p99 and mode, not %s", k)
			}
			return Limit{}, fmt.Sprintf("a budget holds tokens and mode, not %s", k)
		}
	}
	return l, ""
}

// ResolveBudgets is an agent's budgets, from its files broadest first
// (project, then kind): a budget the narrower file sets wins whole.
func ResolveBudgets(files ...BudgetsTable) BudgetsTable {
	out := BudgetsTable{}
	for _, f := range files {
		maps.Copy(out, f)
	}
	return out
}
