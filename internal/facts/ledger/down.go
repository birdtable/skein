package ledger

// The line for a time the Engine was down: its reason, written and read here,
// and a line chained onto a head.

import (
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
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

// Next is l sealed as the line after head on l.Machine's chain, as the bytes
// a store appends.
func Next(head spec.Head, l Line) ([]byte, error) {
	prev := head.Hash
	if head.Seq == 0 {
		prev = Genesis
	}
	l.Schema, l.Seq = Schema, int64(head.Seq)+1 //nolint:gosec // a chain of 2^63 lines is not reached
	sealed, err := Seal(prev, l)
	if err != nil {
		return nil, err
	}
	return sealed.MarshalJSON()
}

// DownLine is the line after head on machine's chain that says the Engine was
// down for project from from to to, written as the Engine is up again.
func DownLine(head spec.Head, machine, project string, from, to time.Time) ([]byte, error) {
	return Next(head, Line{Machine: machine, At: to.UTC(), Project: project, Action: Gap, By: "engine", Reason: DownReason(from, to)})
}
