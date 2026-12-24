package agentdir

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/write"
)

// weights is the file in skein's state folder that keeps what the Engine's
// prune last weighed, folder by folder, so its next run walks only a folder
// that changed.
const weights = "prune-weights.json"

// A Weighed is a folder's Weight as a prune walked it, with what its own
// entry said then (Mod, Size) and when (At): a folder whose entry still says
// the same, within an age, need not be walked again. TooLong is a folder whose
// walk alone took a whole prune's limit and did not end: it has no Weight.
type Weighed struct {
	Weight
	Mod     time.Time `json:"mod"`
	Size    int64     `json:"size"`
	At      time.Time `json:"at"`
	TooLong bool      `json:"tooLong,omitempty"`
}

// Stamp is what path's own entry says, never following a link: when it was
// last changed, its size, and whether it is a folder.
func Stamp(path string) (mod time.Time, size int64, dir bool, err error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return time.Time{}, 0, false, err
	}
	return fi.ModTime(), fi.Size(), fi.IsDir(), nil
}

// LoadWeights is what the Engine's prune kept of its last walk, by path:
// none where nothing was kept, and an error where the file can't be read.
func LoadWeights(state string) (map[string]Weighed, error) {
	b, err := os.ReadFile(filepath.Join(state, weights)) //nolint:gosec // skein's own file in its state folder
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Weighed{}, nil
	}
	if err != nil {
		return map[string]Weighed{}, err
	}
	m := map[string]Weighed{}
	if err := json.Unmarshal(b, &m); err != nil {
		return map[string]Weighed{}, err
	}
	return m, nil
}

// SaveWeights keeps m, whole, for the Engine's next prune.
func SaveWeights(state string, m map[string]Weighed) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return write.File(filepath.Join(state, weights), b, write.Mode(0o600))
}
