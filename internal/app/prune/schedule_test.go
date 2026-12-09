package prune

import (
	"testing"
	"time"
)

// The prune runs once a day on its own, and while the disk is below its
// floor once an hour; nothing pruned yet is a prune now.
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
		want  bool
	}{
		{"never pruned", 0, true, false, true},
		{"pruned an hour ago", time.Hour, false, false, false},
		{"pruned a day ago", 24 * time.Hour, false, false, true},
		{"below the floor, pruned an hour ago", time.Hour, false, true, true},
		{"below the floor, pruned ten minutes ago", 10 * time.Minute, false, true, false},
	} {
		last := now.Add(-c.ago)
		if c.never {
			last = time.Time{}
		}
		if got := Due(last, c.below, now, 24*time.Hour, time.Hour); got != c.want {
			t.Errorf("%s: due %v, want %v", c.name, got, c.want)
		}
	}
}
