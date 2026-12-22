package runlog

// What a fleet's writer asked the forge in the last hour, kept beside the
// lines it holds: the worker that writes them is started again now and then,
// and its count must outlive it.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/write"
)

// spentFile holds the calls: not a .json, so Waiting does not read it as a
// line.
const spentFile = "calls"

// SpentOver is how far back the calls are counted.
const SpentOver = time.Hour

// Calls is how many calls a write made, and when it ended.
type Calls struct {
	At time.Time `json:"at"`
	N  int       `json:"n"`
}

// Spent is the writes of the hour before now, oldest first; a file that does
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

// Spend adds n calls made by now, and lets go of those past the hour.
func (k Kept) Spend(now time.Time, n int) error {
	if k.Dir == "" || n <= 0 {
		return nil
	}
	b, err := json.Marshal(append(k.Spent(now), Calls{At: now, N: n}))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return err
	}
	return write.File(filepath.Join(k.Dir, spentFile), b, write.Mode(0o600))
}
