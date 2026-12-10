// Package jobspool keeps the job runs the Engine did not answer for, one
// file each in skein's state folder, so the next take or release sends them
// again (R9: a run waits on nothing the Engine does). The history's row is
// keyed by the run, so a run sent twice is one row.
package jobspool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Entry is a run waiting in a file.
type Entry struct {
	Run  spec.JobRun
	file string
}

func folder(d paths.Dirs) string {
	if d.State == "" {
		return ""
	}
	return filepath.Join(d.State, "job-runs-unsent")
}

func name(r spec.JobRun) string {
	return fmt.Sprintf("%s-%s-%d-%d.json", r.Machine, r.Job, r.Slot, r.StartedAt.UnixMicro())
}

// Put keeps r over an older copy of the same run. It says nothing: a run
// that cannot be kept is lost as it was.
func Put(d paths.Dirs, r spec.JobRun) {
	dir := folder(d)
	body, err := json.Marshal(r)
	if dir == "" || err != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	_ = write.File(filepath.Join(dir, name(r)), body, write.Mode(0o600)) //nolint:errcheck // a run that cannot be kept is lost as it was
}

// Drop removes r's file, its run kept.
func Drop(d paths.Dirs, r spec.JobRun) {
	if dir := folder(d); dir != "" {
		_ = os.Remove(filepath.Join(dir, name(r))) //nolint:errcheck // its file gone or never made
	}
}

// Pending is the first most runs waiting, oldest name first. A file that is
// no run is removed.
func Pending(d paths.Dirs, most int) []Entry {
	dir := folder(d)
	if dir == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json")) //nolint:errcheck // a bad pattern only; none is read
	var out []Entry
	for _, f := range files {
		if len(out) == most {
			break
		}
		body, err := os.ReadFile(f) //nolint:gosec // a name Glob listed in skein's own spool folder
		var r spec.JobRun
		if err != nil || json.Unmarshal(body, &r) != nil || r.Check() != nil {
			if err == nil {
				_ = os.Remove(f) //nolint:errcheck // a file that is no run is not worth keeping
			}
			continue
		}
		out = append(out, Entry{Run: r, file: f})
	}
	return out
}

// Forget removes e's file, its run kept.
func Forget(e Entry) {
	_ = os.Remove(e.file) //nolint:errcheck // its run is kept, its file gone or not
}
