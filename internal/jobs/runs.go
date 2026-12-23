package jobs

// A detached run's record: skein job <name> --detach starts the run in a
// session of its own and returns, and what the run leaves is kept in a folder
// per run, <state>/_machine/job-runs/<id>, so a later command reads the
// verdict however long the run took.
//
//	run.json    the job, the command (masked), the run's pid and its start
//	exit.json   the exit status, written by the run itself when it ends
//	log         what the run printed

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
)

// keepDetached is how long a run's folder is kept after it ended.
const keepDetached = 7 * 24 * time.Hour

// tailBytes is the most of a log's end LogTail reads: a gate's log can be
// hundreds of megabytes.
const tailBytes = 64 << 10

// detachedPoll is how often Await looks for the run's exit.
const detachedPoll = 500 * time.Millisecond

// ErrNoDetached is a run id nothing is kept for.
var ErrNoDetached = errors.New("no such run")

var detachedID = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)

// Detached is what --detach keeps of a run as it starts it.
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

// detachedFolder is the folder of run id, or ErrNoDetached for a text that is
// no id NewDetached makes, so an id never names a path of its own.
func detachedFolder(d paths.Dirs, id string) (string, error) {
	if !detachedID.MatchString(id) {
		return "", fmt.Errorf("%w: %q is not a run's id", ErrNoDetached, id)
	}
	if d.State == "" {
		return "", errNoState
	}
	return filepath.Join(d.State, paths.MachineScope, "job-runs", id), nil
}

// DetachedLog is the file run id's output goes to.
func DetachedLog(d paths.Dirs, id string) (string, error) {
	f, err := detachedFolder(d, id)
	if err != nil {
		return "", err
	}
	return filepath.Join(f, "log"), nil
}

// NewDetached makes the folder of a run started at now, and removes those of
// the runs that ended more than keepDetached before.
func NewDetached(d paths.Dirs, now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b[:])
	f, err := detachedFolder(d, id)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(f, 0o700); err != nil {
		return "", fmt.Errorf("the run's folder: %w", err)
	}
	forgetEnded(filepath.Dir(f), now)
	return id, nil
}

// forgetEnded removes the folders of dir's runs whose last file was written
// more than keepDetached before now. A run writes its log as it goes and its
// exit last, so one still going is kept.
func forgetEnded(dir string, now time.Time) {
	runs, _ := os.ReadDir(dir) //nolint:errcheck // a folder that can't be read is left as it is
	for _, r := range runs {
		if !detachedID.MatchString(r.Name()) {
			continue
		}
		last := time.Time{}
		for _, name := range []string{"", "run.json", "log", "exit.json"} {
			if fi, err := os.Stat(filepath.Join(dir, r.Name(), name)); err == nil && fi.ModTime().After(last) {
				last = fi.ModTime()
			}
		}
		if !last.IsZero() && now.Sub(last) > keepDetached {
			_ = os.RemoveAll(filepath.Join(dir, r.Name())) //nolint:errcheck // the next run tries again
		}
	}
}

// KeepDetached keeps r, the run as it starts.
func KeepDetached(d paths.Dirs, r Detached) error { return keepIn(d, r.ID, "run.json", r) }

// EndDetached keeps the exit of run id.
func EndDetached(d paths.Dirs, id string, e DetachedEnd) error {
	return keepIn(d, id, "exit.json", e)
}

func keepIn(d paths.Dirs, id, name string, v any) error {
	f, err := detachedFolder(d, id)
	if err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return write.File(filepath.Join(f, name), b, write.Mode(0o600))
}

// readDetached is run id as it started, and its exit, nil while it has none.
func readDetached(d paths.Dirs, id string) (Detached, *DetachedEnd, error) {
	f, err := detachedFolder(d, id)
	if err != nil {
		return Detached{}, nil, err
	}
	var r Detached
	switch err := readIn(filepath.Join(f, "run.json"), &r); {
	case errors.Is(err, fs.ErrNotExist):
		return Detached{}, nil, fmt.Errorf("%w: nothing is kept for %s", ErrNoDetached, id)
	case err != nil:
		return Detached{}, nil, err
	}
	var e DetachedEnd
	switch err := readIn(filepath.Join(f, "exit.json"), &e); {
	case errors.Is(err, fs.ErrNotExist):
		return r, nil, nil
	case err != nil:
		return r, nil, err
	}
	return r, &e, nil
}

func readIn(path string, v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // a file of a run's folder, whose id matched detachedID
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// The states a wait leaves a detached run in.
const (
	DetachedRunning = "running" // it has not ended
	DetachedEnded   = "ended"   // its exit is kept
	DetachedLost    = "lost"    // its process is gone and left no exit: no verdict
)

// A Verdict is what a wait read of a detached run.
type Verdict struct {
	Detached
	State string     `json:"state"`
	Exit  *int       `json:"exit"` // nil but for DetachedEnded
	Ended *time.Time `json:"ended,omitempty"`
	Log   string     `json:"log"`
}

// Await reads run id until it ends, its process is gone (alive), or ctx ends,
// which leaves it DetachedRunning. A liveness that can't be read is no end.
func Await(ctx context.Context, d paths.Dirs, id string, alive kspec.Liveness) (Verdict, error) {
	log, err := DetachedLog(d, id)
	if err != nil {
		return Verdict{}, err
	}
	for {
		run, _, err := readDetached(d, id)
		if err != nil {
			return Verdict{}, err
		}
		// the process is asked first: one that is gone by now has written the
		// exit the read after it finds, if it wrote one at all
		gone := alive(run.PID, run.Start) == kspec.No
		run, end, err := readDetached(d, id)
		v := Verdict{Detached: run, State: DetachedRunning, Log: log}
		switch {
		case err != nil:
			return Verdict{}, err
		case end != nil:
			v.State, v.Exit, v.Ended = DetachedEnded, &end.Code, &end.Ended
			return v, nil
		case gone:
			v.State = DetachedLost
			return v, nil
		}
		select {
		case <-ctx.Done():
			return v, nil
		case <-time.After(detachedPoll):
		}
	}
}

// LogTail is the last n lines of the log at path, of its last tailBytes, and
// "" for a run that has printed nothing.
func LogTail(path string, n int) (string, error) {
	f, err := os.Open(path) //nolint:gosec // DetachedLog's, of an id that matched detachedID
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // a file only read
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	from := max(fi.Size()-tailBytes, 0)
	b, err := io.ReadAll(io.NewSectionReader(f, from, tailBytes))
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\r\n"), "\n")
	if from > 0 && len(lines) > 1 {
		lines = lines[1:] // the first was cut
	}
	return strings.Join(lines[max(len(lines)-n, 0):], "\n"), nil
}
