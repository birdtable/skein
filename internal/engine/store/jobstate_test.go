//go:build cgo

package store

import (
	"testing"
	"time"
)

// What a lane says of its queue and its transaction: the writes waiting and
// the oldest's wait, then what it commits, then how long that took, and a
// write that gave up is no longer waiting.
func TestALaneSaysWhatWaitsAndWhatItDoes(t *testing.T) {
	t.Parallel()
	l := &lane{name: "writer"}
	t0 := time.Date(2026, 12, 10, 14, 0, 0, 0, time.UTC)
	a, b := l.enter(t0), l.enter(t0.Add(2*time.Second))
	s := l.state(t0.Add(5 * time.Second))
	if s.Waiting == nil || *s.Waiting != 2 || *s.LongestWait != 5*time.Second || s.BusySince != nil || s.LastUnit != nil {
		t.Fatalf("two waiting, none busy, none run: %+v", s)
	}
	l.begin([]job{{id: a}}, t0.Add(6*time.Second))
	s = l.state(t0.Add(7 * time.Second))
	if *s.Waiting != 1 || *s.LongestWait != 5*time.Second || s.BusySince == nil || s.BusyWith != "1 write" {
		t.Fatalf("one waiting, one committing: %+v", s)
	}
	l.end(t0.Add(9 * time.Second))
	l.leave(b)
	s = l.state(t0.Add(10 * time.Second))
	if *s.Waiting != 0 || *s.LongestWait != 0 || s.BusySince != nil || s.LastUnit == nil || *s.LastUnit != 3*time.Second {
		t.Fatalf("none waiting, idle, the last unit 3 s: %+v", s)
	}
}
