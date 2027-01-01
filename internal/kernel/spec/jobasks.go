package spec

import "time"

// The two questions a run of skein job asks of the job history as it starts,
// answered by the database, so the week of runs behind an answer stays there.

// A JobPeaksAsk asks what each job of Machine used lately: of its runs
// started at or after Since whose peak was read, the last Runs of them.
type JobPeaksAsk struct {
	Machine string    `json:"machine"`
	Since   time.Time `json:"since"`
	Runs    int       `json:"runs"`
}

// A JobPeak is the largest RSSPeak, in bytes, of the runs of Job a
// JobPeaksAsk names.
type JobPeak struct {
	Job     string `json:"job"`
	RSSPeak int64  `json:"rss_peak"`
}

// A JobProofAsk asks for the latest run of Machine started at or after Since
// that proves Tier of Tree (JobRun.Proof), and of Command where it is set.
type JobProofAsk struct {
	Machine string    `json:"machine"`
	Tier    string    `json:"tier"`
	Tree    string    `json:"tree"`
	Command string    `json:"command,omitempty"`
	Since   time.Time `json:"since"`
}

// Asks is whether r is a run ask may be answered with.
func (ask JobProofAsk) Asks(r JobRun) bool {
	return r.Machine == ask.Machine && !r.StartedAt.Before(ask.Since) &&
		r.Proof(ask.Tier, ask.Tree) && (ask.Command == "" || r.Command == ask.Command)
}

// The socket's calls for the two.
const (
	EngineJobPeaksPath = "/job-runs/peaks"
	EngineJobProofPath = "/job-runs/proof"
)

// EngineJobPeaksAsk asks for the peaks Ask names.
type EngineJobPeaksAsk struct {
	Contract int         `json:"contract"`
	Ask      JobPeaksAsk `json:"ask"`
}

// EngineJobPeaks answers EngineJobPeaksAsk: a row a job, by its name.
type EngineJobPeaks struct {
	Contract int       `json:"contract"`
	Peaks    []JobPeak `json:"peaks"`
}

// EngineJobProofAsk asks for the run Ask names.
type EngineJobProofAsk struct {
	Contract int         `json:"contract"`
	Ask      JobProofAsk `json:"ask"`
}

// EngineJobProof answers EngineJobProofAsk: Run is nil where none proves it.
type EngineJobProof struct {
	Contract int     `json:"contract"`
	Run      *JobRun `json:"run,omitempty"`
}
