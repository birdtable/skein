package prune

import (
	"testing"
	"time"
)

// The prune runs once a day on its own, and while the disk is below its
// floor once an hour; nothing pruned yet is a prune now, and so is a wait on
// the floor that began after the last prune, but not one it already ran for.
//
// What it costs when this fails: the disk fills and every start and heavy
// run waits on the floor with nothing freeing space, or a round walks every
// agent's folder each minute.
func TestThePruneIsDueDailyAndHourlyOnTheFloor(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		ago   time.Duration
		never bool
		below bool
		asked time.Duration // how long ago the latest wait on the floor began, 0 for none
		want  bool
	}{
		{"never pruned", 0, true, false, 0, true},
		{"pruned an hour ago", time.Hour, false, false, 0, false},
		{"pruned a day ago", 24 * time.Hour, false, false, 0, true},
		{"below the floor, pruned an hour ago", time.Hour, false, true, 0, true},
		{"below the floor, pruned ten minutes ago", 10 * time.Minute, false, true, 0, false},
		{"a wait began after the prune ten minutes ago", 10 * time.Minute, false, true, time.Minute, true},
		{"the prune ten minutes ago ran for the wait", 10 * time.Minute, false, true, 20 * time.Minute, false},
	} {
		last := now.Add(-c.ago)
		if c.never {
			last = time.Time{}
		}
		var asked time.Time
		if c.asked != 0 {
			asked = now.Add(-c.asked)
		}
		if got := Due(last, c.below, now, 24*time.Hour, time.Hour, Wait{At: asked, By: "a heavy run"}); (got != "") != c.want {
			t.Errorf("%s: due %q, want due %v", c.name, got, c.want)
		}
	}
}

// The prune's timer is due at the moment Due first says one runs, a day past
// the last or an hour while the disk is below its floor, and not a second
// before.
//
// What it costs when this fails: the timer fires, the prune finds nothing
// due, and none is set again.
func TestThePrunesTimerComesDueWhenThePruneDoes(t *testing.T) {
	t.Parallel()
	last := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for _, below := range []bool{false, true} {
		at := Next(last, below, 24*time.Hour, time.Hour)
		if early := Due(last, below, at.Add(-time.Second), 24*time.Hour, time.Hour, Wait{}); early != "" {
			t.Errorf("below %v: due a second before %s: %q", below, at, early)
		}
		if Due(last, below, at, 24*time.Hour, time.Hour, Wait{}) == "" {
			t.Errorf("below %v: not due at %s", below, at)
		}
	}
	if at := Next(time.Time{}, false, 24*time.Hour, time.Hour); !at.IsZero() {
		t.Errorf("never pruned, and the timer waits until %s", at)
	}
}
