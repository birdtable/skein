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
