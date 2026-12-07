// Package sentlog owns agents/<agent>/sent.json: when an agent last sent to
// each receiver, within a window. It takes the file's lock, counts and
// writes it again whole; whether a count is too many is the caller's rule, and
// this package is the file's one writer.
package sentlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"
	fwrite "github.com/birdtable/go-files/write"
)

// File is the log's name beside an agent's binding file.
const File = "sent.json"

// log maps a receiver to when it was sent to.
type log map[string][]time.Time

// Add counts the sends to to inside window ending at now, then records this
// one at now if the count is under limit. It returns the count before this
// send. The whole read and write is under go-files' lock on <path>.lock, so
// two Adds count both, and the file is replaced whole by write.File, so a
// reader never meets half of it. A file that does not decode is read
// as empty and written again.
func Add(ctx context.Context, path, to string, now time.Time, window time.Duration, limit int) (int, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	held, err := lock.Wait(ctx, path+".lock", "")
	if err != nil {
		return 0, err
	}
	defer held.Release() //nolint:errcheck // the write's error is the one returned
	l := log{}
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state folder
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return 0, err
	default:
		if json.Unmarshal(b, &l) != nil || l == nil {
			l = log{} // empty, short or corrupt: start again
		}
	}
	for k, ts := range l {
		var keep []time.Time
		for _, t := range ts {
			if now.Sub(t) < window && !t.After(now) {
				keep = append(keep, t)
			}
		}
		if len(keep) == 0 {
			delete(l, k)
		} else {
			l[k] = keep
		}
	}
	n := len(l[to])
	if n < limit {
		l[to] = append(l[to], now)
	}
	out, err := json.Marshal(l)
	if err != nil {
		return n, err
	}
	if err := fwrite.File(path, out); err != nil {
		return n, fmt.Errorf("write %s: %w", path, err)
	}
	return n, nil
}
