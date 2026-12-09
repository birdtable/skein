package roster

// The words of a mode, and a finding check refuses at its line: a team's
// attention mode is a security-class key, since refuse stops starts, so a
// word that is neither mode is refused by check, never read as warn. A
// budget has no mode: it warns and never stops, and facts/roster/read
// refuses a mode written on one.

import "fmt"

// The two modes of a team's attention: warn tells the lead, refuse stops
// the start.
const (
	ModeWarn   = "warn"
	ModeRefuse = "refuse"
)

// A BudgetFinding is a mode check refuses, at its line.
type BudgetFinding struct {
	Key, File string
	Line      int
	Text      string
}

func (f BudgetFinding) String() string { return fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.Text) }
