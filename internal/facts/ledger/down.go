package ledger

// The line for a time the Engine was down: its reason, written and read here.

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	downFrom = "skein-engine down from "
	downTo   = " to "
)

// DownReason is a Gap line's reason for the Engine being down: from is the
// last time it is known to have been up, to when it was up again.
func DownReason(from, to time.Time) string {
	return downFrom + from.UTC().Format(time.RFC3339Nano) + downTo + to.UTC().Format(time.RFC3339Nano)
}

// DownSpan reads a reason DownReason wrote, and is false for any other.
func DownSpan(reason string) (from, to time.Time, ok bool) {
	rest, ok := strings.CutPrefix(reason, downFrom)
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	a, b, ok := strings.Cut(rest, downTo)
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	from, err := time.Parse(time.RFC3339Nano, a)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	to, err = time.Parse(time.RFC3339Nano, b)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

// DownLine is machine's line, with no place on its chain yet, that says the
// Engine was down for project from from to to, written as it is up again.
func DownLine(machine, project string, from, to time.Time) ([]byte, error) {
	return json.Marshal(Line{Machine: machine, At: to.UTC(), Project: project, Action: Gap, By: byEngine, Reason: DownReason(from, to)})
}
