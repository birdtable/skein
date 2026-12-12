package jobs

// A detached run's record: skein job --detach starts the run in a session
// of its own and returns, and what the run leaves is kept in a folder per
// run, <state>/job-runs/<id>, so a later command reads the verdict however
// long the run took.
//
//	run.json    who started it, the command (masked), the pid and its start
//	exit.json   the exit code, written when the run ends
//	log         what the run printed

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// DetachedEnv names the run a detached skein job is: set by --detach on the
// process it starts, which writes the run's exit when its command ends.
const DetachedEnv = "SKEIN_JOB_RUN"

// keepDetached is how long a finished run's folder is kept.
const keepDetached = 7 * 24 * time.Hour

// ErrNoDetached is a run id nothing was kept for.
var ErrNoDetached = errors.New("no such run")

var detachedID = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)

// Detached is what --detach keeps of a run when it starts.
type Detached struct {
	ID      string    `json:"id"`
	Job     string    `json:"job"`
	Command string    `json:"command"`
	PID     int       `json:"pid"`
	Start   string    `json:"start"`
	Started time.Time `json:"started"`
}

// DetachedEnd is what the run's own process keeps when its command ends.
type DetachedEnd struct {
	Code  int       `json:"code"`
	Ended time.Time `json:"ended"`
}

func runsDir(d paths.Dirs) string { return filepath.Join(d.State, "job-runs") }

// DetachedFolder is the folder of run id, or ErrNoDetached for an id that is not one
// this makes.
func DetachedFolder(d paths.Dirs, id string) (string, error) {
	if !detachedID.MatchString(id) {
		return "", fmt.Errorf("%w: %q is not a run id", ErrNoDetached, id)
	}
	return filepath.Join(runsDir(d), id), nil
}

// DetachedLog is where run id's output goes.
func DetachedLog(d paths.Dirs, id string) (string, error) {
	f, err := DetachedFolder(d, id)
	return filepath.Join(f, "log"), err
}

// NewDetached makes the folder of a run started at now and forgets the folders
// of runs that ended more than a week before.
func NewDetached(d paths.Dirs, now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b[:])
	f, _ := DetachedFolder(d, id) //nolint:errcheck // the id is made to match
	if err := os.MkdirAll(f, 0o700); err != nil {
		return "", fmt.Errorf("the run's folder: %w", err)
	}
	forgetOld(d, now)
	return id, nil
}

func forgetOld(d paths.Dirs, now time.Time) {
	es, _ := os.ReadDir(runsDir(d)) //nolint:errcheck // a folder that can't be read is left as it is
	for _, e := range es {
		if fi, err := e.Info(); err == nil && detachedID.MatchString(e.Name()) && now.Sub(fi.ModTime()) > keepDetached {
			_ = os.RemoveAll(filepath.Join(runsDir(d), e.Name())) //nolint:errcheck // the next run tries again
		}
	}
}

// WriteDetached keeps r, the run as it starts.
func WriteDetached(d paths.Dirs, r Detached) error { return writeJSON(d, r.ID, "run.json", r) }

// WriteDetachedEnd keeps the exit of run id.
func WriteDetachedEnd(d paths.Dirs, id string, e DetachedEnd) error {
	return writeJSON(d, id, "exit.json", e)
}

func writeJSON(d paths.Dirs, id, name string, v any) error {
	f, err := DetachedFolder(d, id)
	if err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := filepath.Join(f, name+".tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(f, name))
}

// ReadDetached is run id as it started, and its exit where it has ended (nil
// while it has not).
func ReadDetached(d paths.Dirs, id string) (Detached, *DetachedEnd, error) {
	f, err := DetachedFolder(d, id)
	if err != nil {
		return Detached{}, nil, err
	}
	var r Detached
	if err := readJSON(filepath.Join(f, "run.json"), &r); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Detached{}, nil, fmt.Errorf("%w: %s", ErrNoDetached, id)
		}
		return Detached{}, nil, err
	}
	var e DetachedEnd
	switch err := readJSON(filepath.Join(f, "exit.json"), &e); {
	case err == nil:
		return r, &e, nil
	case errors.Is(err, fs.ErrNotExist):
		return r, nil, nil
	default:
		return r, nil, err
	}
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // a file of a run's folder, whose id matched detachedID
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// LogTail is the last n lines of run id's log.
func LogTail(d paths.Dirs, id string, n int) (string, error) {
	p, err := DetachedLog(d, id)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p) //nolint:gosec // the log of a run whose id matched detachedID
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n"), nil
}
