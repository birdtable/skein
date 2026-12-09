package statusread

// When a fleet's worker last finished a round, as status says it (#4695):
// a worker hung in one shows a time that stops moving.

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// LastRound is when fleet's last round finished, as a stamp, "" when no
// worker has finished one here; a file that can't be read adds its line to
// unread.
func LastRound(d paths.Dirs, fleet string, unread []string) (string, []string) {
	at, err := lastRound(d, fleet)
	if err != nil {
		return "", append(unread, "the last round: "+err.Error())
	}
	if at.IsZero() {
		return "", unread
	}
	return clock.Stamp(at), unread
}

func lastRound(d paths.Dirs, fleet string) (time.Time, error) {
	path, err := d.LastRound(fleet)
	if err != nil {
		return time.Time{}, err
	}
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state file, its name checked by paths
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
}
