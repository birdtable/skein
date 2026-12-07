// Package clock holds the two ways skein prints a time, HM and Stamp, both
// in UTC with a Z, so a log read on any machine shows the same hour. Reading and waiting on time is the standard library's,
// with testing/synctest in a test (#3534).
package clock

import "time"

// HM is t as a plan, a status or a refusal says it to a person: the time in
// UTC with a Z, "13:26Z". Every machine reads it the same (#340).
func HM(t time.Time) string { return t.UTC().Format("15:04Z") }

// Stamp is t as a log line carries it: the date and the time in UTC with a
// Z, "2026-10-27T06:09:39Z", so two rounds a day apart never read as one.
func Stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }
