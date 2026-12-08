package keyclass

import (
	"fmt"
	"maps"
	"slices"
)

// inert are the keys this version reads past and nothing acts on, by their
// dotted path in the file that holds them, each with what is to act on it.
// check names each one a file sets, so a setting that does nothing is never
// set in silence. The list only falls (testdata/inert.txt holds it, and its
// test its most), and a release ships it empty: each key is wired by then or
// moves to removed.
var inert = map[string]string{
	"budgets.per_run":  "a run's token ceiling, which warns the lead, is not built yet",
	"budgets.per_item": "a work item's token ceiling, which warns the lead, is not built yet",
	"budget.per_item":  "a kind's token ceiling for a work item, which warns the lead, is not built yet",
	// skein.toml's top-level standdown: only check --suggest shows it.
	"standdown": "no stand-down reads it",
	// a [phases.<name>] table's rollout: kept as the file is read, read by nothing.
	"phases.<name>.rollout": "no restart reads it",
	// [record]'s classes and retention: checked, and no store keeps or drops by them.
	"record.classes":   "no store keeps content by its class yet",
	"record.retention": "no store drops content by its retention yet",
	// a kind's ttl: required of every kind, shown by config show, and no
	// throwaway is stopped by it.
	"ttl": "no throwaway is stopped at its ttl yet",
}

// A Removal is a key a version took away: the version, and what to do
// instead.
type Removal struct {
	Version string
	Instead string
}

// removed are the keys a version took away, by their dotted path: a file
// that still sets one is refused, naming the version and what to do, so a
// key that does nothing is never kept by a file that still reads.
var removed = map[string]Removal{
	"wake_window":            {"v0.4.0", "nothing acted on it, so delete it"},
	"budgets.skein_overhead": {"v0.4.0", "nothing acted on it, so delete it"},
	"budgets.per_run.mode":   {"v0.4.0", "a budget warns and never stops a run, so delete it"},
	"budgets.per_item.mode":  {"v0.4.0", "a budget warns and never stops a run, so delete it"},
	"budget.per_item.mode":   {"v0.4.0", "a budget warns and never stops a run, so delete it"},
}

// Inert is the warning for path, a key set in a file that nothing in this
// version acts on, and whether it is one.
func Inert(path string) (string, bool) {
	why, ok := inert[path]
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%s is read and nothing acts on it in this version: %s", path, why), true
}

// InertKeys are the inert keys, sorted.
func InertKeys() []string { return slices.Sorted(maps.Keys(inert)) }

// Removed is the refusal for path, a key a version took away, and whether
// it is one.
func Removed(path string) (string, bool) {
	r, ok := removed[path]
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%s was removed in %s: %s", path, r.Version, r.Instead), true
}
