package proofline

// A tier's proof of a tree by skein job's own runs: a run of a command the
// job's [jobs.<name>.proves] names for the tier that ended 0 on the clean tree.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Window is how far back a proof is read: a tree is pushed within days of the
// run that proved it.
const Window = 3 * 24 * time.Hour

// A JobAsk is what a proof is asked of: Machine's job history since Since, a
// run that proves Tier of Tree, and of Command where it is set.
type JobAsk struct {
	Machine, Tier, Tree, Command string
	Since                        time.Time
}

// JobProof is the latest of runs that proves a's tier of its tree
// (spec.JobRun.Proof), of a's command where it is set, and false for none.
func JobProof(runs []spec.JobRun, a JobAsk) (spec.JobRun, bool) {
	for _, r := range slices.Backward(runs) {
		if r.Proof(a.Tier, a.Tree) && (a.Command == "" || r.Command == a.Command) {
			return r, true
		}
	}
	return spec.JobRun{}, false
}

// ProvenRun is the latest run in the job history h that a asks for; false for
// none, and the error of a history that could not be read, which is no proof
// (R9).
func ProvenRun(ctx context.Context, h spec.JobHistory, a JobAsk) (spec.JobRun, bool, error) {
	if h == nil {
		return spec.JobRun{}, false, errors.New("this skein keeps no job history")
	}
	runs, err := h.JobRuns(ctx, spec.JobRunsAsk{Machine: a.Machine, Since: a.Since})
	if err != nil {
		return spec.JobRun{}, false, err
	}
	r, ok := JobProof(runs, a)
	return r, ok, nil
}

// By is who and when r proved its tree, as a line says it: "at
// 2026-12-11T05:34:00Z by builder-2", a person where it names no agent.
func By(r spec.JobRun) string {
	who := r.Agent
	if who == "" {
		who = "a person"
	}
	at := r.StartedAt
	if r.EndedAt != nil {
		at = *r.EndedAt
	}
	return "at " + clock.Stamp(at) + " by " + who
}

// jobs is skein proven --tier's one line for a's tree from the job history's
// answer, and whether it is a proof.
func jobs(a JobAsk, r spec.JobRun, ok bool, err error) (line string, proven bool) {
	switch {
	case err != nil:
		return fmt.Sprintf("tree %s not shown proven: the job history unread: %v", a.Tree, err), false
	case !ok:
		return fmt.Sprintf("tree %s not proven: the job history holds no green %s run of it since %s", a.Tree, a.Tier, clock.Stamp(a.Since)), false
	}
	return fmt.Sprintf("tree %s proven %s: the %s tier, skein job %s -- %s exited 0", a.Tree, By(r), a.Tier, r.Job, r.Command), true
}

// Tier writes skein proven --tier's line for a to w, from the job history h,
// and ends as Hosted does.
func Tier(ctx context.Context, w io.Writer, h spec.JobHistory, a JobAsk) int {
	r, ok, err := ProvenRun(ctx, h, a)
	return write(w)(jobs(a, r, ok, err))
}
