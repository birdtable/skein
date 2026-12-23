package github

// A repo's default branch, read through gh api, read only (spec.Forge).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
)

// repoRef is the owner/name a repo is named by.
var repoRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// DefaultBranch is the branch repo, owner/name, builds from. An answer with
// none is an error, never a guessed "main" (R5).
func (r Reader) DefaultBranch(ctx context.Context, repo string) (string, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) {
		return "", fmt.Errorf("%q is not a repo like owner/name", repo)
	}
	out, err := run(ctx, repo, "api", "repos/"+repo)
	if err != nil {
		return "", err
	}
	var v struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.DefaultBranch == "" {
		return "", fmt.Errorf("gh answered for %s with no default branch", repo)
	}
	return v.DefaultBranch, nil
}
