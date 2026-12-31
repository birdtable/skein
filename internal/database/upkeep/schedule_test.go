package upkeep

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A scheduled round backs up a database with no backup, one whose newest is
// the interval old and one dated after now, and no other; one it tried is
// left until the retry pause, so a failing backup is not retried each round.
//
// What it costs when this fails: a database never backed up, every database
// copied each minute, or a full disk filling the log.
func TestAScheduledRoundBacksUpOnlyWhatIsDue(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	k := &Keeper{Say: t.Logf, Disk: disk{bad: "all", last: map[string]time.Time{
		"fleet-old":   at.Add(-24 * time.Hour),
		"fleet-new":   at.Add(-23 * time.Hour),
		"fleet-ahead": at.Add(time.Hour),
	}}}
	h := named("machine", "fleet-ahead", "fleet-new", "fleet-old")
	tried := map[string]time.Time{}
	round := func(after time.Duration) []string {
		var got []string
		for _, b := range k.backup(t.Context(), h, "/b", 1, k.due("/b", 24*time.Hour, at.Add(after), tried)) {
			got = append(got, b.Database)
		}
		return got
	}
	if got, want := round(0), []string{"machine", "fleet-ahead", "fleet-old"}; !slices.Equal(got, want) {
		t.Errorf("the first round backed up %v, want %v", got, want)
	}
	if got := round(retryAfter - time.Second); len(got) != 0 {
		t.Errorf("before the retry pause, %v was tried again", got)
	}
	if got, want := round(retryAfter), []string{"machine", "fleet-ahead", "fleet-old"}; !slices.Equal(got, want) {
		t.Errorf("after the retry pause the round backed up %v, want %v", got, want)
	}
}

// With a folder and no interval, the schedule's rounds back up nothing, not
// even a database that has no backup; with an interval the same rounds do.
//
// What it costs when this fails: a machine whose owner set no schedule gets
// files written on it.
func TestNoIntervalBacksUpNothing(t *testing.T) {
	t.Parallel()
	for every, want := range map[time.Duration][]string{0: nil, time.Hour: {"fleet-acme"}} {
		var copied []string
		ctx, cancel := context.WithCancel(t.Context())
		reads := 0
		k := &Keeper{Tick: time.Millisecond, Disk: disk{copied: &copied}, Schedule: func(context.Context, []spec.HeldDatabase) (spec.BackupSchedule, error) {
			if reads++; reads == 3 {
				cancel()
			}
			return spec.BackupSchedule{To: "/b", Every: every, Keep: 7}, nil
		}}
		k.Scheduled(ctx, named("fleet-acme"))
		cancel()
		if !slices.Equal(copied, want) {
			t.Errorf("every %s backed up %v, want %v", every, copied, want)
		}
	}
}
