package spec

import (
	"context"
	"time"
)

// What the Engine's background jobs are doing, from its socket: the writer,
// the intake and the sweep, each busy with something since a time or idle,
// and what waits on the Engine for room. Anything not read says so (R5).

// EngineJobsPath is the read's path.
const EngineJobsPath = "/engine/jobs"

// A JobState is one background job. BusySince is when it began what it does
// now and BusyWith what that is, both empty while it is idle. Waiting is the
// count of units queued for it and LongestWait how long the oldest has
// waited; LastUnit is how long its last unit took. Each is nil where it is
// not read (Waiting also where the job has no queue to count), LastAt is when
// the job last did its work where it is a periodic one, and Unread, when set, says why the whole row is not (R5: unread,
// never 0). Failed, when set, says when the job's last run failed and why,
// what it worked on left as it was: a compaction's.
type JobState struct {
	Name        string         `json:"name"`
	BusySince   *time.Time     `json:"busy_since,omitempty"`
	BusyWith    string         `json:"busy_with,omitempty"`
	Waiting     *int           `json:"waiting,omitempty"`
	LongestWait *time.Duration `json:"longest_wait,omitempty"`
	LastUnit    *time.Duration `json:"last_unit,omitempty"`
	LastAt      *time.Time     `json:"last_at,omitempty"`
	Unread      string         `json:"unread,omitempty"`
	Failed      string         `json:"failed,omitempty"`
}

// A WaitingRow is Count of What waiting since Since, as "starts for room".
type WaitingRow struct {
	What  string    `json:"what"`
	Count int       `json:"count"`
	Since time.Time `json:"since"`
}

// EngineJobs answers the read. HookP99MS is the p99 of the hook's answers
// over its window in milliseconds, nil where the Engine holds no timings.
type EngineJobs struct {
	Contract  int          `json:"contract"`
	Jobs      []JobState   `json:"jobs"`
	Waiting   []WaitingRow `json:"waiting"`
	HookP99MS *int         `json:"hook_p99_ms,omitempty"`
}

// JobsRead is the Engine's read of its background jobs. A socket that does
// not answer is ErrEngineDown.
type JobsRead interface {
	Jobs(ctx context.Context) (EngineJobs, error)
}
