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

// restartMark is what the mark holds: when the restart began, and whether it is
// over with no new Engine up, after which nobody waits for one.
type restartMark struct {
	At   time.Time `json:"at"`
	Over bool      `json:"over,omitempty"`
}

func markFile(state string) string {
	return filepath.Join(state, spec.EngineSocketFolder, spec.EngineRestartFile)
}

// MarkRestart says in state, skein's state folder, that the Engine stops at
// at to be started again.
func MarkRestart(state string, at time.Time) error {
	return restartMark{At: at.UTC()}.write(state)
}

// EndRestart says in state that the restart that began at at stopped the Engine
// and did not bring one up: it is only down, and no person stopped it.
func EndRestart(state string, at time.Time) error {
	return restartMark{At: at.UTC(), Over: true}.write(state)
}

func (m restartMark) write(state string) error {
	b, err := json.Marshal(m)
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

// ClearRestart takes the mark out: the Engine is up, or was stopped for good.
func ClearRestart(state string) error {
	if err := os.Remove(markFile(state)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the mark that the Engine restarts: %w", err)
	}
	return nil
}

// Restarting is whether the Engine was stopped to be started again, less
// than spec.EngineRestartMost before now. A mark that is over, older, of a time
// to come or not readable counts for nothing: the Engine is then only down.
func (t Traces) Restarting(now time.Time) bool {
	m, ok := t.mark()
	ago := now.Sub(m.At)
	return ok && !m.Over && ago >= 0 && ago < spec.EngineRestartMost
}

// stoppedToRestart is whether s, the last run's end, is a restart's that has
// brought no Engine up: a stop that was asked for, after a mark that is still
// there however old, since the Engine that comes up takes it out.
func (t Traces) stoppedToRestart(s spec.EngineStop) bool {
	m, ok := t.mark()
	return ok && (s.Reason == spec.EngineStopCommand || s.Reason == spec.EngineStopSignal) && !m.At.After(s.At)
}

// mark is the mark, false where there is none that can be read.
func (t Traces) mark() (restartMark, bool) {
	var m restartMark
	b, err := os.ReadFile(filepath.Join(t.Dir, spec.EngineRestartFile))
	return m, err == nil && json.Unmarshal(b, &m) == nil
}
