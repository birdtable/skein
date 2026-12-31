package ledger

// The line for one detail table's sweep.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SweptReason is a Swept line's reason: the table, its cut-off, what was
// deleted, what was kept for a session with no total yet, and the rule's
// days, the setting that set them and its file's version.
func SweptReason(s spec.Swept, rule spec.SweepRule) string {
	r := fmt.Sprintf("%s: %d rows before %s deleted, keep_days %d from %s", s.Table, s.Deleted,
		s.Cutoff.UTC().Format(time.RFC3339), rule.KeepDays, rule.From)
	if rule.Config != "" {
		r += " at " + rule.Config
	}
	if s.Waiting > 0 {
		r += fmt.Sprintf("; %d kept, their session has no total yet", s.Waiting)
	}
	return r
}

// SweptLine is machine's line, with no place on its chain yet, that says
// what a sweep of project's database by the program by, the Engine for "", did
// to s's table at at, under rule.
func SweptLine(machine, project, by string, at time.Time, s spec.Swept, rule spec.SweepRule) ([]byte, error) {
	return json.Marshal(Line{Machine: machine, At: at.UTC(), Project: project, Action: Swept, By: cmp.Or(by, byEngine),
		Config: rule.Config, Reason: SweptReason(s, rule)})
}
