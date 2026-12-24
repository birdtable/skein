package ledger

import (
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// JobTaken is the line skein job writes when it lets a slot go (G-537): what
// the index's job_takes reads.
const JobTaken = spec.LedgerJobTaken

// maxTakeCommand is the longest command a take keeps, well under MaxLine, so
// a long one never loses the line.
const maxTakeCommand = 2 << 10

// A Take is one hold of a job's slot, written once, at its release: a holder
// killed before then wrote none. Command is already masked by its caller.
type Take struct {
	Job     string    `json:"job"`
	Command string    `json:"command"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	WaitedS int64     `json:"waited_s"`
	// Unconfined is why the command could signal any process of the user's:
	// "" where it could not, and on a line an older skein wrote.
	Unconfined string `json:"unconfined,omitempty"`
}

// JobEnded is when agent last let a job's slot go, zero for never: a holder killed
// before it could wrote no line.
func JobEnded(lines []Line, agent string) time.Time {
	var at time.Time
	for _, l := range lines {
		if l.Action == JobTaken && l.By == agent {
			at = l.At
		}
	}
	return at
}

// TakeLine is t's line. by is who took the slot; the line names no Agent,
// since an agent's last line says whether it runs (LastRan, ClosedSince).
func TakeLine(project, by string, t Take) Line {
	if len(t.Command) > maxTakeCommand {
		n := maxTakeCommand
		for n > 0 && !utf8.RuneStart(t.Command[n]) {
			n--
		}
		t.Command = t.Command[:n]
	}
	t.Start, t.End = t.Start.UTC(), t.End.UTC()
	return Line{At: t.End, Project: project, Action: JobTaken, By: by, Reason: t.Job + " slot held", Take: &t}
}
