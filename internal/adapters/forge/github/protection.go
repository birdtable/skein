package github

// A branch's protection, read through gh api, read only (spec.Forge):
// the reviews and the status checks a merge needs, so what a level
// asks can be held against the forge's own gate (D9).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// branchRef is a branch name gh is asked about: no space, no "..", and
// nothing a shell or a URL would read as more than a name.
var branchRef = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// Protection is what repo's branch requires before a merge, as GitHub's
// branch protection says it. A rule it does not name is nil, unread; a
// protection gh could not read is Unread, with gh's own words, and the
// error.
func (r Reader) Protection(ctx context.Context, repo, branch string) (spec.Protection, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) || !branchRef.MatchString(branch) {
		err := fmt.Errorf("%q on %q is not a branch of a repo like owner/name", branch, repo)
		return spec.Protection{Unread: err.Error()}, err
	}
	out, err := run(ctx, repo+" "+branch+"'s protection", "api", "repos/"+repo+"/branches/"+url.PathEscape(branch)+"/protection")
	if err != nil {
		return spec.Protection{Unread: err.Error()}, err
	}
	return readProtection(out)
}

// readProtection is GitHub's protection JSON as a spec.Protection.
func readProtection(b []byte) (spec.Protection, error) {
	var v struct {
		Reviews *struct {
			Count *int `json:"required_approving_review_count"`
		} `json:"required_pull_request_reviews"`
		Checks *struct {
			Contexts []string `json:"contexts"`
		} `json:"required_status_checks"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		err = fmt.Errorf("gh answered with no protection: %w", err)
		return spec.Protection{Unread: err.Error()}, err
	}
	var p spec.Protection
	if v.Reviews != nil && v.Reviews.Count != nil {
		n := *v.Reviews.Count
		p.Reviews = &n
	}
	if v.Checks != nil {
		p.Checks = append([]string{}, v.Checks.Contexts...)
	}
	return p, nil
}
