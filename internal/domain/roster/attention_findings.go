package roster

// Whether each team's attention mode is one skein has. Like a budget's, it
// is a security-class key, since refuse stops starts: a word that is
// neither mode is refused by check, never read as warn. The modes come in
// as values, read by facts/roster/read.

import "fmt"

// An AttentionMode is one team's attention mode as written, and where.
type AttentionMode struct {
	Team, Mode, File string
	Line             int
}

// AttentionFindings refuses each mode that is neither warn nor refuse,
// naming the team, in the order given. A finding is a BudgetFinding, the
// one shape check reads a mode's refusal in.
func AttentionFindings(modes []AttentionMode) []BudgetFinding {
	var out []BudgetFinding
	for _, m := range modes {
		if m.Mode == ModeWarn || m.Mode == ModeRefuse {
			continue
		}
		key := "teams." + m.Team + ".attention"
		out = append(out, BudgetFinding{Key: key, File: m.File, Line: m.Line,
			Text: fmt.Sprintf("%s.mode: %q is not a mode: it is %s or %s", key, m.Mode, ModeWarn, ModeRefuse)})
	}
	return out
}
