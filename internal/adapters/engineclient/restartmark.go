package engineclient

// The mark of a planned restart. Between one Engine's let-go of its lock and
// the next one's take nothing shows that it is coming back: whoever restarts
// it says so in a file of its folder, for a hook and a send that find it down.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	filewrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// restartMark is what the mark holds: when the restart began.
type restartMark struct {
	At time.Time `json:"at"`
}

func markFile(state string) string {
	return filepath.Join(state, spec.EngineSocketFolder, spec.EngineRestartFile)
}

// MarkRestart says in state, skein's state folder, that the Engine stops at
// at to be started again.
func MarkRestart(state string, at time.Time) error {
	b, err := json.Marshal(restartMark{At: at.UTC()})
	if err != nil {
		return err
	}
	file := markFile(state)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := filewrite.File(file, append(b, '\n'), filewrite.Mode(0o600)); err != nil {
		return fmt.Errorf("the mark that the Engine restarts, %s: %w", file, err)
	}
	return nil
}

// ClearRestart takes the mark out: the Engine is up, or will not be.
func ClearRestart(state string) error {
	if err := os.Remove(markFile(state)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the mark that the Engine restarts: %w", err)
	}
	return nil
}

// Restarting is whether the Engine was stopped to be started again, less
// than spec.EngineRestartMost before now. A mark that is older, of a time to
// come or not readable counts for nothing: the Engine is then only down.
func (t Traces) Restarting(now time.Time) bool {
	b, err := os.ReadFile(filepath.Join(t.Dir, spec.EngineRestartFile))
	if err != nil {
		return false
	}
	var m restartMark
	if err := json.Unmarshal(b, &m); err != nil {
		return false
	}
	ago := now.Sub(m.At)
	return ago >= 0 && ago < spec.EngineRestartMost
}
