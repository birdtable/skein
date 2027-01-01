package spec

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"
)

// A JobRun is one run of skein job holding a slot, a row of the record's
// job_runs: written when the slot is taken and again when it is let go.
// EndedAt and Exit are nil until then, and for good where the holder died
// before it could say. Load is the machine's one-minute load average and
// Pressure its memory pressure word, each nil or "" where unread (R5).
//
// What the run used and what it ran under, written with its end: CPUS is the
// CPU time, user and system, of the command's processes in seconds; RSSPeak
// the largest resident set their tree held at one sample, in bytes; LoadMax
// and LoadMean the one-minute load over the run's samples, its take and its
// release among them. Each is nil where it could not be read, never 0 (R5).
// LoadSuspect marks a run that timed out or was killed while its mean load was
// above the machine's cores (Suspect): a red that load may have made, to run
// alone before it is diagnosed.
type JobRun struct {
	Machine       string     `json:"machine"`
	Job           string     `json:"job"`
	Slot          int        `json:"slot"`
	StartedAt     time.Time  `json:"started_at"`
	QueuedAt      time.Time  `json:"queued_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	Exit          *int       `json:"exit,omitempty"`
	Project       string     `json:"project,omitempty"`
	Agent         string     `json:"agent,omitempty"`
	Kind          string     `json:"kind,omitempty"`
	Priority      int        `json:"priority"`
	Command       string     `json:"command"`
	LoadStart     *float64   `json:"load_start,omitempty"`
	LoadEnd       *float64   `json:"load_end,omitempty"`
	PressureStart string     `json:"pressure_start,omitempty"`
	PressureEnd   string     `json:"pressure_end,omitempty"`
	CPUS          *float64   `json:"cpu_s,omitempty"`
	RSSPeak       *int64     `json:"rss_peak,omitempty"`
	LoadMax       *float64   `json:"load_max,omitempty"`
	LoadMean      *float64   `json:"load_mean,omitempty"`
	LoadSuspect   bool       `json:"load_suspect,omitempty"`
	// Tree is the tree of the worktree the run ran in, where nothing in it
	// was changed, staged or untracked at its take and still at its release;
	// "" where it was not clean, not a repo, or changed while it ran.
	Tree string `json:"tree,omitempty"`
	// Proves is the tier its job's proves names for its command
	// ([jobs.<name>.proves] in machine.toml), "" for none.
	Proves string `json:"proves,omitempty"`
}

// Proof is whether r proves tier of tree: a run of a command tier names that
// ended 0 on the clean tree. tree is the hash or its first seven characters
// or more.
func (r JobRun) Proof(tier, tree string) bool {
	return tier != "" && r.Proves == tier && r.Exit != nil && *r.Exit == 0 &&
		len(tree) >= 7 && r.Tree != "" && strings.HasPrefix(r.Tree, tree)
}

// Check is r as the record would keep it, or ErrRefusedRow saying why not.
func (r JobRun) Check() error {
	switch {
	case r.Machine == "" || r.Job == "" || r.StartedAt.IsZero() || r.QueuedAt.IsZero():
		return fmt.Errorf("%w: a job run names its machine, its job, when it was queued and when it started: %+v", ErrRefusedRow, r)
	case r.Slot < 0 || r.QueuedAt.After(r.StartedAt):
		return fmt.Errorf("%w: a job run holds a slot from 0 and starts after it is queued: %+v", ErrRefusedRow, r)
	case (r.EndedAt == nil) != (r.Exit == nil):
		return fmt.Errorf("%w: a job run's end has both when and its exit: %+v", ErrRefusedRow, r)
	case r.EndedAt != nil && r.EndedAt.Before(r.StartedAt):
		return fmt.Errorf("%w: a job run ends after it starts: %+v", ErrRefusedRow, r)
	case r.LoadStart != nil && *r.LoadStart < 0, r.LoadEnd != nil && *r.LoadEnd < 0,
		r.LoadMax != nil && *r.LoadMax < 0, r.LoadMean != nil && *r.LoadMean < 0:
		return fmt.Errorf("%w: a load is not below 0: %+v", ErrRefusedRow, r)
	case r.CPUS != nil && *r.CPUS < 0, r.RSSPeak != nil && *r.RSSPeak < 0:
		return fmt.Errorf("%w: a run's CPU time and resident set are not below 0: %+v", ErrRefusedRow, r)
	case r.LoadSuspect && (r.Exit == nil || *r.Exit == 0):
		return fmt.Errorf("%w: only a run that ended non-zero is load-suspect: %+v", ErrRefusedRow, r)
	}
	return nil
}

// Waited is how long r waited for its slot.
func (r JobRun) Waited() time.Duration { return r.StartedAt.Sub(r.QueuedAt) }

// Ran is how long r held its slot, false while it has no end.
func (r JobRun) Ran() (time.Duration, bool) {
	if r.EndedAt == nil {
		return 0, false
	}
	return r.EndedAt.Sub(r.StartedAt), true
}

// A JobRunsAsk narrows a read of the job history: runs of Machine started
// at or after Since (zero: every run kept), and of Agent where it is set, the
// load-suspect ones alone where LoadSuspect is, after After where it is set, and at most Limit of them where it is above
// 0. After and Limit read the history a page at a time: a key, not a count
// of rows, so a run dropped as the oldest between two pages moves no other.
type JobRunsAsk struct {
	Machine string    `json:"machine"`
	Since   time.Time `json:"since"`
	Agent   string    `json:"agent,omitempty"`
	// LoadSuspect leaves out every run not marked JobRun.LoadSuspect.
	LoadSuspect bool       `json:"load_suspect,omitempty"`
	After       *JobRunKey `json:"after,omitempty"`
	Limit       int        `json:"limit,omitempty"`
}

// A JobRunKey is what tells a machine's runs apart, in the order the job
// history reads them: when the run started, then its job, then its slot.
type JobRunKey struct {
	StartedAt time.Time `json:"started_at"`
	Job       string    `json:"job"`
	Slot      int       `json:"slot"`
}

// Key is r's JobRunKey.
func (r JobRun) Key() JobRunKey { return JobRunKey{StartedAt: r.StartedAt, Job: r.Job, Slot: r.Slot} }

// Compare is -1 where k reads before o, 1 where after, and 0 for the same run.
func (k JobRunKey) Compare(o JobRunKey) int {
	if c := k.StartedAt.Compare(o.StartedAt); c != 0 {
		return c
	}
	if c := strings.Compare(k.Job, o.Job); c != 0 {
		return c
	}
	return cmp.Compare(k.Slot, o.Slot)
}

// Asks is whether ask reads r, Limit aside.
func (ask JobRunsAsk) Asks(r JobRun) bool {
	return r.Machine == ask.Machine && !r.StartedAt.Before(ask.Since) && (ask.Agent == "" || r.Agent == ask.Agent) &&
		(!ask.LoadSuspect || r.LoadSuspect) &&
		(ask.After == nil || r.Key().Compare(*ask.After) > 0)
}

// JobHistory is the runs of skein job, kept in the machine's database.
// KeepJobRun writes the row of r's machine, job, slot and start, over one
// kept already, and drops every run of r's machine that started before
// before (zero drops none); JobRuns is the runs ask names, in JobRunKey's
// order. JobPeaks is a row a job, by its name, none for a job with no peak
// read, and LastProof the last in JobRunKey's order of the runs ask may be
// answered with, false for none.
type JobHistory interface { //nolint:iface // port: the store implements it and skein job calls it, outside this package
	KeepJobRun(ctx context.Context, r JobRun, before time.Time) error
	JobRuns(ctx context.Context, ask JobRunsAsk) ([]JobRun, error)
	JobPeaks(ctx context.Context, ask JobPeaksAsk) ([]JobPeak, error)
	LastProof(ctx context.Context, ask JobProofAsk) (JobRun, bool, error)
}

// The socket's calls on the job history.
const (
	EngineKeepJobRunPath = "/job-runs/keep"
	EngineJobRunsPath    = "/job-runs/read"
)

// EngineKeepJobRun writes Run, dropping the machine's runs started before
// Before.
type EngineKeepJobRun struct {
	Contract int       `json:"contract"`
	Run      JobRun    `json:"run"`
	Before   time.Time `json:"before"`
}

// EngineJobRunsAsk asks for the runs Ask names.
type EngineJobRunsAsk struct {
	Contract int        `json:"contract"`
	Ask      JobRunsAsk `json:"ask"`
}

// EngineJobRuns answers EngineJobRunsAsk: a page of the runs, in
// JobRunKey's order, up to DoorPageBytes unless its one run is larger. More
// says runs follow the last of these, which the next page reads after.
type EngineJobRuns struct {
	Contract int      `json:"contract"`
	Runs     []JobRun `json:"runs"`
	More     bool     `json:"more,omitempty"`
}

// Suspect is whether a run that ended with exit, its mean load mean on cores
// cores, is load-suspect: the load above the cores, and an exit that load can
// cause, timed out (124, as timeout ends) or killed (137). Any other red, as a
// compile error, is the command's own whatever the load was. An unread mean or
// core count is never suspect (R5).
func Suspect(exit int, mean *float64, cores int) bool {
	return (exit == 124 || exit == 137) && mean != nil && cores > 0 && *mean > float64(cores)
}
