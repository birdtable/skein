package roster

import (
	"slices"
	"strings"
	"testing"
)

// The file add writes for a kind is the starter's own when the kind is one,
// and a blank one when it is not: each key a kind may set, once, commented,
// the runtime's in the runtime's own table.
//
// What it costs when this fails: add writes a starter kind as a blank file,
// or a new kind with a key missing, or in a table where skein refuses it.
func TestAKindsFileIsItsStarterOrEveryKeyItMaySet(t *testing.T) {
	t.Parallel()
	if got := string(KindTemplate("builder", []byte("model = \"opus\"\n"))); got != "model = \"opus\"\n" {
		t.Errorf("a starter kind's file is %q, not the starter's own", got)
	}
	top, block, ok := strings.Cut(string(KindTemplate("designer", nil)), "\n[runtime.claude]\n")
	if !ok || !strings.HasPrefix(top, "# The designer kind: ") {
		t.Fatalf("the blank file has no runtime table, or does not name its kind:\n%s", top)
	}
	above, under := strings.Split(top, "\n"), strings.Split(block, "\n")
	for _, k := range Keys() {
		line, want, not := "# "+k.Name+" =", above, under
		if IsRuntimeKey(k.Name) {
			want, not = under, above
		}
		n := 0
		if slices.Contains(k.Levels, LevelKind) && !k.KindOnly() {
			n = 1
		}
		if got := count(want, line); got != n || count(not, line) != 0 {
			t.Errorf("%s is there %d times in its table and %d in the other, want %d and 0", k.Name, got, count(not, line), n)
		}
	}
}

// count is how many of lines are line.
func count(lines []string, line string) int {
	n := 0
	for _, l := range lines {
		if l == line {
			n++
		}
	}
	return n
}
