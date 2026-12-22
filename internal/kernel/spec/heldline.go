package spec

import "time"

// A HeldLine is a run-log line of Project's agent Who, kept on the machine
// since Since and not written yet, with why. ID names it among its project's.
type HeldLine struct {
	Project, ID, Who, Text, Why string
	Since                       time.Time
}

// HeldLines are the run-log lines held too long, as skein-engine tells their
// writers of them. Overdue is the ones no writer was told of, oldest first,
// with an error for what could not be read beside them, and Told marks one
// told, which Overdue then leaves out.
type HeldLines interface { //nolint:iface // port: app/nowline fills it and the engine's process calls it, outside this package
	Overdue(now time.Time) ([]HeldLine, error)
	Told(l HeldLine) error
}
