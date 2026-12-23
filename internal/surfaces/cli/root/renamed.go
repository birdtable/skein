package root

import (
	"strings"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// renamedWidth is the longest line of the help's renamed block.
const renamedWidth = 76

// renamedBlock is help's "Renamed in 0.6": each retired command beside what
// is typed now, from the one table the refusals read, a few to a line. A
// command with nothing in its place is left to its own refusal.
func renamedBlock() string {
	var b strings.Builder
	b.WriteString("Renamed in 0.6, old -> new:\n")
	line := " "
	for _, r := range retired.All() {
		if r.Kind != retired.Command || r.New == "" {
			continue
		}
		pair := " " + r.Old + " -> " + r.New + ";"
		if len(line)+len(pair) > renamedWidth && line != " " {
			b.WriteString(line + "\n")
			line = " "
		}
		line += pair
	}
	b.WriteString(strings.TrimSuffix(line, ";"))
	return b.String()
}
