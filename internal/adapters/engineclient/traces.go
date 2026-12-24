package engineclient

// What the engine left in its folder, read from the files: no call of its
// socket.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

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

// LogTail is the log's last n lines that are not blank, from the last
// logTailBytes of each day file, today's first and then the days before
// it, newest first, until n are read, secrets redacted.
func (t Traces) LogTail(n int) ([]string, error) {
	files, err := t.days()
	if err != nil {
		return nil, err
	}
	var lines []string
	for i := len(files) - 1; i >= 0 && len(lines) < n; i-- {
		day, err := tail(files[i])
		if err != nil {
			return nil, err
		}
		lines = append(day, lines...)
	}
	return lines[max(len(lines)-n, 0):], nil
}

// days is the log's files, oldest first, today's last: the day log's old
// files are named for it with the time they were set aside
// (engine-2026-12-05T00-00-00.000-time.log), so their names sort by day.
// The panic file is not among them.
func (t Traces) days() ([]string, error) {
	ext := filepath.Ext(spec.EngineLogFile)
	old, err := filepath.Glob(filepath.Join(t.Dir, strings.TrimSuffix(spec.EngineLogFile, ext)+"-*"+ext))
	if err != nil {
		return nil, err
	}
	old = slices.DeleteFunc(old, func(p string) bool { return filepath.Base(p) == spec.EnginePanicFile })
	slices.Sort(old)
	return append(old, filepath.Join(t.Dir, spec.EngineLogFile)), nil
}

// tail is the lines that are not blank in the last logTailBytes of the file
// at path, redacted, none where it is not there.
func tail(path string) (lines []string, err error) {
	f, err := os.Open(filepath.Clean(path)) // a day file of the Engine's folder, by days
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
	return lines, nil
}

// LastStop is how the engine's last run ended, and whether a restart ended it
// and brought no other up.
func (t Traces) LastStop() (spec.EngineStop, bool, error) {
	var s spec.EngineStop
	b, err := os.ReadFile(filepath.Join(t.Dir, spec.EngineStopFile))
	if errors.Is(err, fs.ErrNotExist) {
		return s, false, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return s, false, fmt.Errorf("how the Engine's last run ended: %w", err)
	}
	s.Restart = t.stoppedToRestart(s)
	return s, true, nil
}

// Panics is the path of the panic file where it holds anything.
func (t Traces) Panics() (string, error) {
	path := filepath.Join(t.Dir, spec.EnginePanicFile)
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", err
	case info.Size() == 0:
		return "", nil
	}
	return path, nil
}
