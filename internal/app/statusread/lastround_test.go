package statusread

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Status says when the fleet's last round finished, nothing when none has,
// and what it could not read when the reading fails or none is wired.
//
// What it costs when this fails: a worker hung in a round looks the same
// as one waiting for its next trigger.
func TestStatusSaysTheFleetsLastRound(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: "state"}
	at := func(when time.Time, err error) func(string, string) (time.Time, error) {
		return func(state, fleet string) (time.Time, error) {
			if state != "state" || fleet != "acme" {
				t.Errorf("read %q, %q", state, fleet)
			}
			return when, err
		}
	}
	if stamp, unread := lastRound(at(time.Time{}, nil), d, "acme", nil); stamp != "" || len(unread) != 0 {
		t.Errorf("none yet: %q, %q", stamp, unread)
	}
	if stamp, unread := lastRound(at(time.Date(2026, 12, 9, 23, 45, 1, 0, time.UTC), nil), d, "acme", nil); stamp != "2026-12-09T23:45:01Z" || len(unread) != 0 {
		t.Errorf("finished: %q, %q", stamp, unread)
	}
	if stamp, unread := lastRound(at(time.Time{}, errors.New("soon")), d, "acme", []string{"a home"}); stamp != "" || len(unread) != 2 || unread[1] != "the last round: soon" {
		t.Errorf("unread: %q, %q", stamp, unread)
	}
	if stamp, unread := lastRound(nil, d, "acme", nil); stamp != "" || len(unread) != 1 {
		t.Errorf("no reader: %q, %q", stamp, unread)
	}
}
