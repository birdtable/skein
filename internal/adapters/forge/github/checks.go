package github

// The check runs on a ref, read through gh api, read only (spec.Forge, the CI
// source's proofs).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// refName is a branch, a tag or a commit as one gh api path segment holds it.
var refName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// Checks are the check runs on ref of repo, owner/name, each its name, how it
// ended, the commit it ran on and where to read it. A run that has not ended
// says the state it is in (queued, in_progress), never a pass: State is the
// conclusion when there is one and the status when there is none. An answer
// that is cut short, or gh could not read, is an error, never a shorter or an
// empty list (R5).
func (r Reader) Checks(ctx context.Context, repo, ref string) ([]spec.Check, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) {
		return nil, fmt.Errorf("%q is not a repo like owner/name", repo)
	}
	if !refName.MatchString(ref) || strings.Contains(ref, "..") {
		return nil, fmt.Errorf("%q is not a branch, tag or commit", ref)
	}
	out, err := run(ctx, repo+"'s checks on "+ref, "api", "repos/"+repo+"/commits/"+ref+"/check-runs?per_page=100")
	if err != nil {
		return nil, err
	}
	var v struct {
		Total *int `json:"total_count"`
		Runs  []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HeadSHA    string `json:"head_sha"`
			DetailsURL string `json:"details_url"`
		} `json:"check_runs"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.Total == nil {
		return nil, fmt.Errorf("gh answered for %s's checks on %s with no check runs", repo, ref)
	}
	if *v.Total != len(v.Runs) {
		return nil, fmt.Errorf("gh answered for %s's checks on %s with %d of %d runs", repo, ref, len(v.Runs), *v.Total)
	}
	checks := make([]spec.Check, 0, len(v.Runs))
	for _, r := range v.Runs {
		state := r.Conclusion
		if state == "" {
			state = r.Status
		}
		if r.Name == "" || state == "" {
			return nil, fmt.Errorf("gh answered for %s's checks on %s with a run that has no name or state", repo, ref)
		}
		checks = append(checks, spec.Check{Name: r.Name, State: state, Conclusion: r.Conclusion, HeadSHA: r.HeadSHA, DetailsURL: r.DetailsURL})
	}
	return checks, nil
}
