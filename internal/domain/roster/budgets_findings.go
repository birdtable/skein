package roster

// Whether each budget's mode is one skein has. A mode is a
// security-class key, since refuse stops starts: a word
// that is neither mode is refused by check, never read as warn. The modes
// come in as values, read by facts/roster/read.

import "fmt"

// The two modes, the words domain/budget/contract's Mode holds (warn and
// refuse): warn tells the lead, refuse stops the start.
const (
	ModeWarn   = "warn"
	ModeRefuse = "refuse"
)

// A BudgetMode is one budget's mode as written, and where.
type BudgetMode struct {
	Key, Mode, File string
	Line            int
}

// A BudgetFinding is a mode check refuses, at its line.
type BudgetFinding struct {
	Key, File string
	Line      int
	Text      string
}

func (f BudgetFinding) String() string { return fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.Text) }

// BudgetsFindings refuses each mode that is neither warn nor refuse,
// naming the pair, in the order given.
func BudgetsFindings(modes []BudgetMode) []BudgetFinding {
	var out []BudgetFinding
	for _, m := range modes {
		if m.Mode == ModeWarn || m.Mode == ModeRefuse {
			continue
		}
		out = append(out, BudgetFinding{Key: m.Key, File: m.File, Line: m.Line,
			Text: fmt.Sprintf("budgets.%s.mode: %q is not a mode: it is %s or %s", m.Key, m.Mode, ModeWarn, ModeRefuse)})
	}
	return out
}
