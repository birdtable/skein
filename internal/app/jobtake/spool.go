package jobtake

// A run the Engine did not answer for is kept in a file and sent again by
// the next take or release, so a busy Engine loses no run from the job
// history: the history's row is keyed by the run, so a run sent twice is
// one row.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// spoolFolder is where unsent runs wait, in skein's state folder; "" where
// the state folder is not known.
func spoolFolder(d paths.Dirs) string {
	if d.State == "" {
		return ""
	}
	return filepath.Join(d.State, "job-runs-unsent")
}

func spoolName(r spec.JobRun) string {
	return fmt.Sprintf("%s-%s-%d-%d.json", r.Machine, r.Job, r.Slot, r.StartedAt.UnixMicro())
}

// spool keeps r where the next take sends it from, over an older copy of
// the same run. It says nothing: a run that cannot be kept is lost as it was.
func spool(d paths.Dirs, r spec.JobRun) {
	dir := spoolFolder(d)
	body, err := json.Marshal(r)
	if dir == "" || err != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	_ = write.File(filepath.Join(dir, spoolName(r)), body, write.Mode(0o600)) //nolint:errcheck // a run that cannot be kept is lost as it was
}

// unspool removes r's file, its run kept.
func unspool(d paths.Dirs, r spec.JobRun) {
	if dir := spoolFolder(d); dir != "" {
		_ = os.Remove(filepath.Join(dir, spoolName(r))) //nolint:errcheck,gosec // its file gone or never made
	}
}

// resend sends the runs waiting in files, oldest name first and at most
// resendMax, stopping at the first the Engine does not answer.
func (t *Timer) resend(ctx context.Context) {
	dir := spoolFolder(t.d)
	if dir == "" {
		return
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*.json")) //nolint:errcheck // a bad pattern only; none is read
	for _, name := range names[:min(len(names), resendMax)] {
		body, err := os.ReadFile(name) //nolint:gosec // a name Glob listed in skein's own spool folder
		var r spec.JobRun
		if err != nil || json.Unmarshal(body, &r) != nil || r.Check() != nil {
			if !strings.HasSuffix(name, ".json") || err == nil {
				_ = os.Remove(name) //nolint:errcheck,gosec // a file that is no run is not worth keeping
			}
			continue
		}
		if t.keepOne(ctx, r) != nil {
			return
		}
		_ = os.Remove(name) //nolint:errcheck,gosec // its run is kept, its file gone or not
	}
}

// resendMax bounds the runs one take or release sends again.
const resendMax = 5
