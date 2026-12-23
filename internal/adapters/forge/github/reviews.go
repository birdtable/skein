package github

// A pull request's reviews, read through gh api, read only (spec.Forge).

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Reviews are pr's reviews, owner/repo#123, oldest first, each its author
// and its state as GitHub says it. A pull request gh could not read is an
// error, never no reviews (R5).
func (r Reader) Reviews(ctx context.Context, pr string) ([]spec.Review, error) {
	ctx = r.within(ctx)
	m := ticketRef.FindStringSubmatch(pr)
	if m == nil {
		return nil, fmt.Errorf("%q is not a pull request like owner/repo#123", pr)
	}
	out, err := run(ctx, pr+"'s reviews", "api", "repos/"+m[1]+"/"+m[2]+"/pulls/"+m[3]+"/reviews?per_page=100")
	if err != nil {
		return nil, err
	}
	var v []struct {
		User *struct {
			Login string `json:"login"`
		} `json:"user"`
		State string `json:"state"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("gh answered for %s with no reviews: %w", pr, err)
	}
	reviews := make([]spec.Review, 0, len(v))
	for _, r := range v {
		who := ""
		if r.User != nil {
			who = r.User.Login
		}
		reviews = append(reviews, spec.Review{Author: who, State: r.State})
	}
	return reviews, nil
}
