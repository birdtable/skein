package cmd

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/talk"
)

// A command's read of the operator's focus answers for focusYoung and no
// longer, and never for a time before it was made: a clock set back reads
// again.
//
// What it costs when this fails: a round types a note into a session the
// operator has just focused on, from a read made before they did, or each
// send reads eight hours of turns twice.
func TestAReadOfTheFocusAnswersForTwoSeconds(t *testing.T) { //nolint:paralleltest // serial: it wires the binary's event source
	var reads atomic.Int64
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return countedEvents{&reads} }))
	m := mailbox{envDirs(t), &talk.Taken{}}
	at := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		now  time.Time
		want int64 // the reads made in all, once it has asked
	}{
		{"the first ask", at, 1},
		{"the same moment", at, 1},
		{"two seconds on", at.Add(focusYoung), 1},
		{"past two seconds", at.Add(focusYoung + time.Nanosecond), 2},
		{"the clock went back", at, 3},
		{"young again from there", at.Add(time.Second), 3},
	} {
		got := m.taken("acme", c.now)
		if reads.Load() != c.want {
			t.Errorf("%s: %d reads in all, want %d", c.name, reads.Load(), c.want)
		}
		if age := c.now.Sub(got.At); age < 0 || age > focusYoung {
			t.Errorf("%s: answered from a read %s old", c.name, age)
		}
	}
}
