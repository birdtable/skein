package keyclass

import (
	"fmt"
	"maps"
	"slices"
)

// inert is the keys this version reads past and nothing acts on, by their
// dotted path in the file that holds them, each with what is to act on it.
// check names each one a file sets, so a setting that does nothing is never
// set in silence. The list only falls (testdata/inert.txt holds it, and its
// test its most), and a release ships it empty: each key is wired by then or
// moves to removed.
func inert() map[string]string {
	return map[string]string{}
}

// A Removal is a key a version took away: the version, and what to do
// instead.
type Removal struct {
	Version string
	Instead string
}

// removed is the keys a version took away, by their dotted path: a file
// that still sets one is refused, naming the version and what to do, so a
// key that does nothing is never kept by a file that still reads.
func removed() map[string]Removal {
	const v040 = "v0.4.0"
	return map[string]Removal{
		"wake_window":           {v040, "nothing acted on it, so delete it"},
		"record.classes":        {v040, "nothing kept content by its class, so delete it"},
		"record.retention":      {v040, "nothing dropped content by its retention, so delete it"},
		"standdown":             {v040, "no stand-down read it, so delete it"},
		"phases.<name>.rollout": {v040, "no restart read it, so delete it"},
		"ttl":                   {v040, "no throwaway was stopped at it, so delete it"},
	}
}

// Inert is the warning for path, a key set in a file that nothing in this
// version acts on, and whether it is one.
func Inert(path string) (string, bool) {
	why, ok := inert()[path]
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%s is read and nothing acts on it in this version: %s", path, why), true
}

// InertKeys are the inert keys, sorted.
func InertKeys() []string { return slices.Sorted(maps.Keys(inert())) }

// Removed is the refusal for path, a key a version took away, and whether
// it is one.
func Removed(path string) (string, bool) {
	r, ok := removed()[path]
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%s was removed in %s: %s", path, r.Version, r.Instead), true
}
