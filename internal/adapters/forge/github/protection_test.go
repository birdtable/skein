package github

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fakeGh points SKEIN_GH at the fake, answering with the fixture named, or
// with nothing (gh exits 1, HTTP 404) when it is "".
func fakeGh(t *testing.T, fixture string) {
	t.Helper()
	fake := standin.Place(t, t.TempDir(), "gh")
	t.Setenv("SKEIN_GH", fake)
	state := filepath.Join(t.TempDir(), "answer.json")
	if fixture != "" {
		b, err := os.ReadFile(filepath.Join("testdata", fixture)) //nolint:gosec // the test's own fixture
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(state, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SKEIN_FAKE_GH_STATE", state)
}

// #1946: a branch's protection is read through gh api: the approving
// reviews and the status checks a merge needs. A rule the protection does
// not name is unread, never 0 or none; a protection gh cannot read is
// unread with gh's own words.
//
// What it costs when this fails: a branch that needs no review reads as
// one that needs none on purpose, and the forge's gate is taken as met.
func TestProtection(t *testing.T) {
	ctx := context.Background()
	fakeGh(t, "protection.json")
	p, err := Reader{}.Protection(ctx, "acme/shop", "main")
	if err != nil || p.Unread != "" || p.Reviews == nil || *p.Reviews != 2 || !slices.Equal(p.Checks, []string{"make check", "e2e"}) {
		t.Fatalf("the fixture: %+v %v", p, err)
	}

	for body, want := range map[string]func(spec.Protection) bool{
		// no rule named: both unread
		`{}`: func(p spec.Protection) bool { return p.Reviews == nil && p.Checks == nil && p.Unread == "" },
		// a review rule needing none, and a check rule naming none
		`{"required_pull_request_reviews":{"required_approving_review_count":0},"required_status_checks":{"contexts":[]}}`: func(p spec.Protection) bool {
			return p.Reviews != nil && *p.Reviews == 0 && p.Checks != nil && len(p.Checks) == 0
		},
	} {
		state := os.Getenv("SKEIN_FAKE_GH_STATE")
		if err := os.WriteFile(state, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if p, err := (Reader{}).Protection(ctx, "acme/shop", "main"); err != nil || !want(p) {
			t.Errorf("%s: required reviews %s, checks %v, unread %q, %v", body, reviews(p.Reviews), p.Checks, p.Unread, err)
		}
	}

	fakeGh(t, "")
	p, err = Reader{}.Protection(ctx, "acme/shop", "main")
	if err == nil || p.Reviews != nil || p.Checks != nil || !strings.Contains(p.Unread, "404") {
		t.Errorf("gh failed: %+v %v", p, err)
	}
	for _, bad := range [][2]string{{"acme", "main"}, {"acme/shop", "a b"}, {"acme/shop", ""}} {
		if p, err := (Reader{}).Protection(ctx, bad[0], bad[1]); err == nil || p.Unread == "" {
			t.Errorf("%q on %q was read: %+v", bad[1], bad[0], p)
		}
	}
}

// #1946: a pull request's reviews are read through gh api, oldest first,
// each its author and state; a pull request gh cannot read is an error,
// never no reviews.
//
// What it costs when this fails: an unread review list reads as a pull
// request nobody has reviewed, or approvals are lost.
func TestReviews(t *testing.T) {
	ctx := context.Background()
	fakeGh(t, "reviews.json")
	got, err := Reader{}.Reviews(ctx, "acme/shop#62")
	want := []spec.Review{{Author: "builder-2", State: "COMMENTED"}, {Author: "lead", State: "CHANGES_REQUESTED"}, {Author: "lead", State: "APPROVED"}, {Author: "", State: "APPROVED"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	fakeGh(t, "")
	if got, err := (Reader{}).Reviews(ctx, "acme/shop#62"); err == nil || got != nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("gh failed: %+v %v", got, err)
	}
	if _, err := (Reader{}).Reviews(ctx, "acme/shop/62"); err == nil {
		t.Error("a pull request that is not owner/repo#N was read")
	}
}

// reviews is a required review count as a person reads it: unread for nil.
func reviews(n *int) string {
	if n == nil {
		return "unread"
	}
	return strconv.Itoa(*n)
}
