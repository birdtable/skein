package gate

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// A command read once answers each pattern as reading it for that pattern
// does, under the old names of the list it asks for too, and a pattern costs
// no second reading of the command.
//
// What it costs when this fails: a denied command runs, or each of an
// agent's thousand rules reads the same command line again.
func TestACommandIsReadOnceForManyPatterns(t *testing.T) { //nolint:paralleltest // AllocsPerRun counts the whole process, so nothing runs beside it
	for _, c := range []struct {
		pattern, line string
		want          bool
	}{
		{"git push *", "git push origin main", true},
		{"git push *", "git pull", false},
		{"npm run * --prod", "npm run build --prod", true},
		{"skein status *", "skein agent --json", true}, // the old name of that list
		{"skein status *", "skein agent stop builder-2", false},
		{"make deploy", "make deploy", true},
	} {
		words := strings.Fields(c.line)
		p := Named(strings.Fields(c.pattern))
		each := readArgv(words).match(p, 0) || slices.ContainsFunc(retired.Listed(words), func(old []string) bool { return readArgv(old).match(p, 0) })
		if got := ReadCommand(words).Match(c.pattern); got != c.want || got != each || got != Match(c.pattern, words) {
			t.Errorf("%q under %q: read once %v, read for the pattern %v, want %v", c.line, c.pattern, got, each, c.want)
		}
	}
	words := strings.Fields("git push origin main")
	cmd := ReadCommand(words)
	once := testing.AllocsPerRun(20, func() { cmd.Match("make deploy *") })
	whole := testing.AllocsPerRun(20, func() { Match("make deploy *", words) })
	if once >= whole {
		t.Errorf("a pattern takes %v allocations on a command already read, and %v with the reading", once, whole)
	}
}
