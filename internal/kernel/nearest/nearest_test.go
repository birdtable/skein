package nearest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type job struct {
	Slots    int      `toml:"slots"`
	Commands []string `toml:"commands,omitempty"`
	skipped  int      // unexported: never a key
	Hidden   int      `toml:"-"`
}

type file struct {
	Cap    *int           `toml:"cap"`
	Jobs   map[string]job `toml:"jobs"`
	Agent  []job          `toml:"agent"`
	Free   map[string]any `toml:"defaults"`
	Plain  string
	Memory *job `toml:"memory"`
}

// Keys reads a table's keys from the struct the file decodes into,
// stepping over a map's free names and an array of tables' index, and
// knows none where the table takes anything.
//
// What it costs when this fails: a typo in skein.toml or machine.toml gets
// no "Did you mean", or one naming a key from another table.
func TestKeysReadTheTableAtThePath(t *testing.T) {
	_ = job{skipped: 1}
	for _, c := range []struct {
		path []string
		want []string
	}{
		{nil, []string{"Plain", "agent", "cap", "defaults", "jobs", "memory"}},
		{[]string{"jobs", "heavy-test"}, []string{"commands", "slots"}},
		{[]string{"agent"}, []string{"commands", "slots"}},
		{[]string{"memory"}, []string{"commands", "slots"}},
		{[]string{"defaults"}, nil},
		{[]string{"cap"}, nil},
		{[]string{"nope"}, nil},
	} {
		if got := Keys(file{}, c.path); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v, want %v", c.path, got, c.want)
		}
	}
}

// Key suggests for the first part of a path its table does not hold: the
// last part where every table before it is known, a misspelt table where
// the path goes on past it, and never a map's free name.
//
// What it costs when this fails: a misspelt table, [jbos.x] for [jobs.x],
// is told as unknown with no "Did you mean".
func TestKeyIsNearestTheFirstPartTheFileDoesNotHold(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		path []string
		want string
	}{
		{[]string{"capp"}, "cap"},
		{[]string{"jobs", "heavy-test", "slot"}, "slots"},
		{[]string{"jbos", "heavy-test"}, "jobs"},
		{[]string{"jbos", "heavy-test", "slots"}, "jobs"},
		{[]string{"memry", "x"}, "memory"},
		{[]string{"jobs", "anything-at-all"}, ""},
		{[]string{"defaults", "anything"}, ""},
		{[]string{"zzzzzz", "x"}, ""},
		{[]string{"cap", "x"}, ""},
		{nil, ""},
	} {
		if got := Key(file{}, c.path); got != c.want {
			t.Errorf("%v: %q, want %q", c.path, got, c.want)
		}
	}
}

// Name suggests the near word, a prefix, or nothing when nothing is near.
func TestNameIsTheNearWordOrNone(t *testing.T) {
	known := []string{"cap", "idle_timeout", "swap_used", "slots", "model", "lead"}
	for got, want := range map[string]string{"capp": "cap", "idel_timeout": "idle_timeout", "swap_usd": "swap_used", "slot": "slots", "laed": "lead", "mod": "model", "zzzzzz": "", "xy": ""} {
		if s := Name(got, known); s != want {
			t.Errorf("%q: %q, want %q", got, s, want)
		}
	}
}

// A prefix of 3 or more counts as one edit, and of two names as near, the
// alphabetically first is said ("stat" is one from "start" and a prefix of
// "status"); a 2-character prefix is no prefix.
//
// What it costs when this fails: "Did you mean" names a different key from
// one run to the next, or none for a word cut short.
func TestAPrefixIsOneEditAndTiesGoAlphabetically(t *testing.T) {
	known := []string{"stamp", "status", "start", "stop"}
	for got, want := range map[string]string{"sta": "stamp", "stat": "start", "stam": "stamp", "st": ""} {
		if s := Name(got, known); s != want {
			t.Errorf("%q: %q, want %q", got, s, want)
		}
	}
}

// The package keeps no edit distance of its own: go-edlib computes it, and
// what is here is the pick, the threshold, Keys and Key, the pick over
// Keys (A-42, #3555). It fails when a function this list does not name is
// declared beside them.
func TestNearestHoldsNoDistanceOfItsOwn(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	allowed := []string{"Name", "Key", "Keys", "table", "field", "tomlName"}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && !slices.Contains(allowed, fn.Name.Name) {
				t.Errorf("%s declares %s: the distance is go-edlib's, and nearest holds only the pick and Keys", name, fn.Name.Name)
			}
		}
	}
}
