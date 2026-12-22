package proc

// A session record's start text: what a record writes as a process's
// start, so a binding and a record name one process and a pid given again is
// not read as the first. On macOS it is ps's lstart in UTC, to the second; on
// Linux the start in clock ticks from boot, /proc's stat field 22. go-proc
// reads the start as a Born; this file turns one into the other, and is the
// only place the text's form is known.

import (
	"strconv"
	"strings"
	"time"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// lstart is ps's lstart, the layout of a record's start text on macOS.
const lstart = spec.ProcStartLayout

// FormatStart is b as a record writes its start: the clock ticks where the
// system counts them (Linux), else the time as lstart in UTC; "" for the zero
// Born, which is no start.
func FormatStart(b goproc.Born) string {
	if n, ok := b.Ticks(); ok {
		return strconv.FormatUint(n, 10)
	}
	if t := b.Time(); !t.IsZero() {
		return t.UTC().Format(lstart)
	}
	return ""
}

// StartMatches is whether text, a record's start, names the process that
// started at b: the same clock ticks on Linux, the same second on macOS. An
// empty text or the zero Born matches nothing.
func StartMatches(text string, b goproc.Born) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	if n, ok := b.Ticks(); ok {
		got, err := strconv.ParseUint(text, 10, 64)
		return err == nil && got == n
	}
	t := b.Time()
	if t.IsZero() {
		return false
	}
	at, ok := When(text)
	return ok && at.Equal(t.UTC().Truncate(time.Second))
}
