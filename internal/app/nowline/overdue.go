package nowline

// The held lines no writer has taken for LeadAfter: status says them, and
// skein-engine tells each one's writer once (engine/host/process), whether
// or not the fleet has a worker.

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// noWriter is why a line waits where nothing else is known of it.
const noWriter = "no worker of the fleet has written it"

// Overdue is project's lines under state held for LeadAfter or more at now,
// oldest first, those told to their writer among them.
func Overdue(state, project string, now time.Time) ([]spec.HeldLine, error) {
	return overdue(state, project, now, false)
}

// overdue is Overdue, without the lines told where untold.
func overdue(state, project string, now time.Time, untold bool) ([]spec.HeldLine, error) {
	k := Keeping(Runs{}, state, project).Kept
	if k.Dir == "" {
		return nil, nil
	}
	held, err := k.Waiting()
	_, failing, _ := k.Failing()
	var out []spec.HeldLine
	for _, h := range held {
		if now.Sub(h.Held) < LeadAfter || untold && k.IsTold(h) {
			continue
		}
		out = append(out, spec.HeldLine{Project: project, ID: h.ID(), Who: h.Who, Text: h.Text, Since: h.Held, Why: cmp.Or(failing, h.Why, noWriter)})
	}
	return out, err
}

// OverdueSaid is lines, Overdue's, in one line for status, "" for none.
func OverdueSaid(lines []spec.HeldLine) string {
	if len(lines) == 0 {
		return ""
	}
	n := "1 run-log line is"
	if len(lines) > 1 {
		n = fmt.Sprintf("%d run-log lines are", len(lines))
	}
	return fmt.Sprintf("%s held and not written since %s: %s", n, lines[0].Since.UTC().Format("15:04Z"), lines[0].Why)
}

// Untold is every project's held lines under the state folder it names, as
// skein-engine tells their writers of them.
type Untold string

var _ spec.HeldLines = Untold("")

// Overdue is spec.HeldLines'.
func (u Untold) Overdue(now time.Time) ([]spec.HeldLine, error) {
	projects, err := os.ReadDir(string(u))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	errs := []error{err}
	var out []spec.HeldLine
	for _, p := range projects {
		if !p.IsDir() || !paths.IsName(p.Name()) {
			continue
		}
		lines, err := overdue(string(u), p.Name(), now, true)
		out, errs = append(out, lines...), append(errs, err)
	}
	return out, errors.Join(errs...)
}

// Told is spec.HeldLines'.
func (u Untold) Told(l spec.HeldLine) error {
	return Keeping(Runs{}, string(u), l.Project).Kept.Told(l.ID)
}
