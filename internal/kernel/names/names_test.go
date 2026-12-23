package names

import (
	"slices"
	"strings"
	"testing"
)

// Expand fills in every command's {key} with its name, and leaves a brace
// that names no command as it is.
//
// What it costs when this fails: help tells a person to type `skein {check}`,
// or a rename in this package misses the help that names the command.
func TestExpandFillsInEveryCommandAndNothingElse(t *testing.T) {
	keys := Keys()
	if len(keys) == 0 {
		t.Fatal("no keys, so this checked nothing")
	}
	for _, k := range keys {
		if got := Expand("skein {" + k + "}"); strings.Contains(got, "{") || got != "skein "+byKey()[k] {
			t.Errorf("{%s} expands to %q", k, got)
		}
	}
	for _, s := range []string{"no braces", "{project} and {", `{"pid":1}`} {
		if got := Expand(s); got != s {
			t.Errorf("Expand(%q) = %q", s, got)
		}
	}
}

// Every name is unique, lower case, and no prefix of another but a noun of
// its verbs:
// two commands typed the same is one command lost, and a name inside
// another is a typo that runs the wrong one the day prefix matching is on.
func TestEveryNameIsItsOwn(t *testing.T) {
	var all []string
	for _, v := range byKey() {
		all = append(all, v)
	}
	slices.Sort(all)
	if len(all) < 18 {
		t.Fatalf("%d names", len(all))
	}
	if c := slices.Compact(slices.Clone(all)); len(c) != len(all) {
		t.Errorf("a name is used twice: %v", all)
	}
	for _, a := range all {
		if a != strings.ToLower(a) {
			t.Errorf("%q is not lower case", a)
		}
		for _, b := range all {
			if a != b && strings.HasPrefix(b, a) && !strings.HasPrefix(b, a+" ") {
				t.Errorf("%q is a prefix of %q", a, b)
			}
		}
	}
}
