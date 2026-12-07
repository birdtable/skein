package process

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"
)

// dated backs up by saying so, with each database's newest backup as the
// test sets it.
type dated struct {
	o    *opened
	last map[string]time.Time
	bad  error
}

func (d dated) Copy(_ context.Context, _ io.Closer, _, name string, _ int) (string, error) {
	d.o.say("copy " + name)
	return name, d.bad
}

func (d dated) Last(_, name string) (string, time.Time, error) { return "", d.last[name], nil }

// A scheduled round backs up a database with no backup, one whose newest is
// the interval old and one dated after now, and no other; one it tried is
// left until the retry pause, so a failing backup is not retried each round.
//
// What it costs when this fails: a database never backed up, every database
// copied each minute, or a full disk filling the log.
func TestAScheduledRoundBacksUpOnlyWhatIsDue(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	o := &opened{}
	c := dated{o: o, bad: errors.New("no room"), last: map[string]time.Time{
		"fleet-old":   at.Add(-24 * time.Hour),
		"fleet-new":   at.Add(-23 * time.Hour),
		"fleet-ahead": at.Add(time.Hour),
	}}
	f := backed(t, o, c, "old", "new", "ahead")
	tried := map[string]time.Time{}
	round := func(after time.Duration) []string {
		var got []string
		for _, b := range f.backup(t.Context(), "/b", 1, due("/b", 24*time.Hour, at.Add(after), tried, t.Logf)) {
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
