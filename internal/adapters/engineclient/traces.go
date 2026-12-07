package engineclient

// What the engine left in its folder, read from the files: no call of its
// socket.

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// logTailBytes is the most of the log's end LogTail reads.
const logTailBytes = 64 << 10

// Traces reads the folder of one engine, Dir.
type Traces struct{ Dir string }

var _ spec.EngineTraces = Traces{}

// TracesAt is the Traces of the engine whose state folder is state.
func TracesAt(state string) Traces {
	return Traces{Dir: filepath.Join(state, spec.EngineSocketFolder)}
}

// LastUp is the time in the engine's file, the zero time where it has none.
func (t Traces) LastUp() (time.Time, error) {
	b, err := os.ReadFile(filepath.Join(t.Dir, spec.EngineBeatFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return time.Time{}, nil
	case err != nil:
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
}

// LogTail is the log's last n lines that are not blank, from its last
// logTailBytes, secrets redacted.
func (t Traces) LogTail(n int) (lines []string, err error) {
	f, err := os.Open(filepath.Join(t.Dir, spec.EngineLogFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	from := max(info.Size()-logTailBytes, 0)
	b, err := io.ReadAll(io.NewSectionReader(f, from, logTailBytes))
	if err != nil {
		return nil, err
	}
	all := strings.Split(string(b), "\n")
	if from > 0 {
		all = all[1:] // the first is the end of a line
	}
	for _, l := range all {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, redact.Shapes().String(l))
		}
	}
	return lines[max(len(lines)-n, 0):], nil
}
