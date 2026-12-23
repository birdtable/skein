package classes_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/roster/internal/classes"
)

// A row is one key of the table: its name, its class, its TOML type and the
// levels that may set it, in the words the golden prints, and for a key
// the roster proposes, its mark and its default.
type row struct{ name, class, typ, levels, mark string }

func (r row) String() string {
	s := fmt.Sprintf("%-22s %-10s %-6s %s", r.name, r.class, r.typ, r.levels)
	if r.mark != "" {
		s += "  " + r.mark
	}
	return s
}

// proposedRows are the keys the roster proposes beyond the key table,
// after its keys, each marked proposed with its default.
func proposedRows() []row {
	var out []row
	for _, k := range roster.ProposedKeys() {
		r := row{name: k.Name, class: k.Class, typ: k.Type, levels: k.Levels}
		if k.Proposed {
			r.mark = "proposed, default " + k.Default
		}
		out = append(out, r)
	}
	return out
}

// TestKeyTable holds every key of the roster's table, in its order, to
// testdata/key-table.golden: its class, its type and the levels that may set
// it. After them come the keys the roster proposes, each marked proposed with
// its default. SKEIN_GOLDEN=write writes it again.
//
// What it costs when this fails: a key changes its class, type or levels
// with no golden line moving, and a rename meant to change names only
// changes how a key merges.
func TestKeyTable(t *testing.T) {
	t.Parallel()
	rows := append(readTable(t), proposedRows()...)
	var got strings.Builder
	fmt.Fprintf(&got, "# key                  class      type   levels\n")
	for _, r := range rows {
		fmt.Fprintln(&got, r)
	}
	p := filepath.Join("testdata", "key-table.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(p, []byte(got.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v: SKEIN_GOLDEN=write go test -run TestKeyTable writes it", err)
	}
	want := map[string]string{}
	var order []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if f := strings.Fields(l); len(f) > 0 && !strings.HasPrefix(l, "#") {
			want[f[0]] = l
			order = append(order, f[0])
		}
	}
	seen := map[string]bool{}
	var now []string
	for _, r := range rows {
		seen[r.name] = true
		now = append(now, r.name)
		switch w, ok := want[r.name]; {
		case !ok:
			t.Errorf("%s is a key the golden does not hold: %s", r.name, r)
		case w != r.String():
			t.Errorf("%s moved:\n  golden %s\n  table  %s", r.name, w, r)
		}
	}
	for _, n := range order {
		if !seen[n] {
			t.Errorf("%s is in the golden and no longer a key", n)
		}
	}
	if !t.Failed() && strings.Join(order, " ") != strings.Join(now, " ") {
		t.Errorf("the keys are in another order than the golden's, which is config show's:\n  golden %s\n  table  %s", strings.Join(order, " "), strings.Join(now, " "))
	}
}

// The roster has six key classes, each named by its word and read
// back from it, with Locked new and no key of the table in it (11.2).
//
// What it costs when this fails: a class prints under one word and parses
// under another, or a key is locked that a kind or an agent still sets.
func TestTheSixClasses(t *testing.T) {
	t.Parallel()
	want := []string{"override", "strictest", "grant", "deny", "accumulate", "locked"}
	if len(classes.All()) != len(want) {
		t.Fatalf("%d classes, want %d", len(classes.All()), len(want))
	}
	for i, c := range classes.All() {
		if c.String() != want[i] {
			t.Errorf("class %d is %q, want %q", i, c, want[i])
		}
		if p, ok := classes.Parse(want[i]); !ok || p != c {
			t.Errorf("classes.Parse(%q) = %v %v, want %v", want[i], p, ok, c)
		}
	}
	if _, ok := classes.Parse("ceiling"); ok {
		t.Error("Parse read an old name")
	}
	if s := classes.Class(9).String(); s != "class(9)" {
		t.Errorf("an unknown class prints %q", s)
	}
	for _, r := range readTable(t) {
		if r.class == classes.Locked.String() {
			t.Errorf("%s is locked, and no key is", r.name)
		}
	}
}

// readTable is the roster's key table as rows, each key once.
func readTable(t *testing.T) []row {
	t.Helper()
	var rows []row
	seen := map[string]bool{}
	for _, k := range roster.Keys() {
		if seen[k.Name] {
			t.Errorf("%s is in the table twice", k.Name)
		}
		seen[k.Name] = true
		levels := make([]string, len(k.Levels))
		for i, l := range k.Levels {
			levels[i] = l.String()
		}
		rows = append(rows, row{name: k.Name, class: k.Class.String(), typ: k.Type.String(), levels: strings.Join(levels, " ")})
	}
	if len(rows) == 0 {
		t.Fatal("the key table is empty: the test holds nothing")
	}
	return rows
}
