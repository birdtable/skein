package runlog

// What a fleet's run log asked the forge in the last hour, kept beside the
// lines it holds: the worker that writes them is started again now and then,
// and its count must outlive it. Each call is counted before it starts, so a
// worker that is killed leaves no call uncounted, and under a lock, so two
// processes that write at once each count the other's.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-files/write"
)

// spentFile holds the calls, and spentLock is held while one is added: not
// a .json, so Waiting does not read either as a line.
const (
	spentFile = "calls"
	spentLock = "calls.lock"
)

// SpentOver is how far back the calls are counted.
const SpentOver = time.Hour

// spendWait is the longest a call waits for another's count to be kept.
const spendWait = 5 * time.Second

// Calls is how many calls were started, and when.
type Calls struct {
	At time.Time `json:"at"`
	N  int       `json:"n"`
}

// Spent is the calls of the hour before now, oldest first; a file that does
// not read is none (R9: the count fails open, and the forge's own limit
// still holds).
func (k Kept) Spent(now time.Time) []Calls {
	b, err := os.ReadFile(filepath.Join(k.Dir, spentFile))
	var all, out []Calls
	if k.Dir == "" || err != nil || json.Unmarshal(b, &all) != nil {
		return nil
	}
	for _, c := range all {
		if age := now.Sub(c.At); age < SpentOver && age > -SpentOver {
			out = append(out, c)
		}
	}
	return out
}

// Spend counts one call more, about to start at now, and lets go of those
// past the hour. It is false, and counts nothing, where the hour has had
// most already; its error is a call that could not be counted.
func (k Kept) Spend(ctx context.Context, now time.Time, most int) (ok bool, err error) {
	if k.Dir == "" {
		return false, errors.New("no folder to keep the run log's calls in")
	}
	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, spendWait)
	defer cancel()
	l, err := lock.Wait(ctx, filepath.Join(k.Dir, spentLock), "")
	if err != nil {
		return false, err
	}
	defer func() { _ = l.Release() }() //nolint:errcheck // a lock not let go is let go as the process ends
	spent := k.Spent(now)
	n := 0
	for _, c := range spent {
		n += c.N
	}
	if n >= most {
		return false, nil
	}
	b, err := json.Marshal(append(spent, Calls{At: now, N: 1}))
	if err != nil {
		return false, err
	}
	return true, write.File(filepath.Join(k.Dir, spentFile), b, write.Mode(0o600))
}
