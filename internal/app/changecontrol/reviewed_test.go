package changecontrol_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/app/changecontrol"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// forge answers Reviews from its map and counts each pull request's reads;
// a pull request it does not hold could not be read. Subtests share one,
// side by side, so its count is behind a lock.
type forge struct {
	mu      sync.Mutex
	reviews map[string][]spec.Review
	reads   map[string]int
}

func (f *forge) Reviews(_ context.Context, pr string) ([]spec.Review, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.reads == nil {
		f.reads = map[string]int{}
	}
	f.reads[pr]++
	r, ok := f.reviews[pr]
	if !ok {
		return nil, errors.New("HTTP 502")
	}
	return r, nil
}

func approved(who string) spec.Review { return spec.Review{Author: who, State: "APPROVED"} }

func one(t *testing.T, read changecontrol.Reviews, v changecontrol.Version) changecontrol.Result {
	t.Helper()
	r := changecontrol.Reviewed(context.Background(), read, []changecontrol.Version{v})
	if r.Off || len(r.Results) != 1 {
		t.Fatalf("Reviewed = %+v, want one result", r)
	}
	return r.Results[0]
}

// TestReviewedFindsAVersionItsAuthorAloneApproved is the reviewed change's case and its
// drive: a version whose pull request only its author approved is a
// finding; the same pull request approved by another person is not.
func TestReviewedFindsAVersionItsAuthorAloneApproved(t *testing.T) {
	t.Parallel()
	v := changecontrol.Version{Agent: "builder-2", ID: "0123456789abcdef", PR: "acme/roster#7", Author: "hub"}
	f := &forge{reviews: map[string][]spec.Review{"acme/roster#7": {approved("hub")}}}
	r := changecontrol.Reviewed(context.Background(), f, []changecontrol.Version{v})
	got := r.Findings()
	if len(got) != 1 || got[0].Agent != "builder-2" || got[0].Version != v.ID {
		t.Fatalf("findings = %+v, want builder-2's version", got)
	}
	if want := "acme/roster#7 has no approver but its author, hub"; got[0].Why != want {
		t.Errorf("why = %q, want %q", got[0].Why, want)
	}

	f.reviews["acme/roster#7"] = append(f.reviews["acme/roster#7"], approved("lead"))
	res := one(t, f, v)
	if res.Status != changecontrol.StatusReviewed || !slices.Equal(res.Approvers, []string{"lead"}) {
		t.Errorf("approved by lead: %+v, want reviewed by lead alone", res)
	}
}

// TestReviewedStatuses holds each status to its case: no approval, no pull
// request, an author not read and a reader that fails are never reviewed,
// and the last two are unread.
func TestReviewedStatuses(t *testing.T) {
	t.Parallel()
	f := &forge{reviews: map[string][]spec.Review{
		"acme/roster#1": {},
		"acme/roster#2": {{Author: "lead", State: "COMMENTED"}},
		"acme/roster#3": {approved("Lead")},
	}}
	for _, c := range []struct {
		name string
		v    changecontrol.Version
		want changecontrol.Status
		why  string
	}{
		{"no reviews", changecontrol.Version{PR: "acme/roster#1", Author: "hub"}, changecontrol.StatusUnreviewed, "acme/roster#1 has no approval"},
		{"a comment", changecontrol.Version{PR: "acme/roster#2", Author: "hub"}, changecontrol.StatusUnreviewed, "acme/roster#2 has no approval"},
		{"no pull request", changecontrol.Version{Author: "hub"}, changecontrol.StatusUnreviewed, "its commit came by no pull request"},
		{"author unread", changecontrol.Version{PR: "acme/roster#1"}, changecontrol.StatusUnread, "the author of acme/roster#1 was not read"},
		{"reviews unread", changecontrol.Version{PR: "acme/roster#9", Author: "hub"}, changecontrol.StatusUnread, "the reviews of acme/roster#9 could not be read: HTTP 502"},
		{"author in another case", changecontrol.Version{PR: "acme/roster#3", Author: "lead"}, changecontrol.StatusUnreviewed, "acme/roster#3 has no approver but its author, lead"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := one(t, f, c.v)
			if got.Status != c.want || got.Why != c.why || len(got.Approvers) != 0 {
				t.Errorf("got %+v, want %s: %q", got, c.want, c.why)
			}
		})
	}
}

// TestReviewedOffWithNoReader is no forge configured: off, with no
// result, never a clean report.
func TestReviewedOffWithNoReader(t *testing.T) {
	t.Parallel()
	r := changecontrol.Reviewed(context.Background(), nil, []changecontrol.Version{{Agent: "hub", PR: "acme/roster#1", Author: "hub"}})
	if !r.Off || len(r.Results) != 0 || len(r.Findings()) != 0 || len(r.Unread()) != 0 {
		t.Errorf("Reviewed(nil) = %+v, want off with no results", r)
	}
	if on := changecontrol.Reviewed(context.Background(), &forge{}, nil); on.Off {
		t.Error("a reader with no versions is off")
	}
}

// TestReviewedReadsEachPullRequestOnce: agents whose versions came by one
// pull request share one read, and a failed read is not tried again.
func TestReviewedReadsEachPullRequestOnce(t *testing.T) {
	t.Parallel()
	f := &forge{reviews: map[string][]spec.Review{"acme/roster#7": {approved("lead")}}}
	vs := []changecontrol.Version{
		{Agent: "hub", PR: "acme/roster#7", Author: "hub"},
		{Agent: "builder-2", PR: "acme/roster#7", Author: "hub"},
		{Agent: "builder-3", PR: "acme/roster#8", Author: "hub"},
		{Agent: "builder-4", PR: "acme/roster#8", Author: "hub"},
	}
	r := changecontrol.Reviewed(context.Background(), f, vs)
	if f.reads["acme/roster#7"] != 1 || f.reads["acme/roster#8"] != 1 {
		t.Errorf("reads = %v, want each pull request once", f.reads)
	}
	var agents []string
	for _, x := range r.Results {
		agents = append(agents, x.Agent)
	}
	if !slices.Equal(agents, []string{"hub", "builder-2", "builder-3", "builder-4"}) {
		t.Errorf("results in order %v, want the order handed in", agents)
	}
	if len(r.Unread()) != 2 {
		t.Errorf("unread = %+v, want builder-3 and builder-4", r.Unread())
	}
}

// TestApproversCountsEachReviewersStandingReview: a later dismissal or
// change request undoes an approval, a later comment does not, and a review
// with no author approves for no one.
func TestApproversCountsEachReviewersStandingReview(t *testing.T) {
	t.Parallel()
	got := changecontrol.Approvers([]spec.Review{
		approved("lead"),
		{Author: "lead", State: "COMMENTED"},
		approved("steward"),
		{Author: "steward", State: "DISMISSED"},
		approved("checker"),
		{Author: "Checker", State: "CHANGES_REQUESTED"},
		{Author: "e2e", State: "CHANGES_REQUESTED"},
		approved("e2e"),
		approved(""),
		{Author: "hub", State: "approved"},
	})
	if want := []string{"e2e", "hub", "lead"}; !slices.Equal(got, want) {
		t.Errorf("Approvers = %v, want %v", got, want)
	}
}
