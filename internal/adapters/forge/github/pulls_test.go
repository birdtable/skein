package github

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A repo's open pull requests are read through one gh api graphql query, each
// with its head branch and commit, that commit's message (its trailers) and
// the CI runs on that commit: a run's
// id, its workflow, its status and, once completed, its conclusion, when its
// last job ended and each job's conclusion, in REST's lower-case words. A
// suite with no check run is an app's placeholder and no run; a run still
// going has no conclusion, never a pass. An answer gh could not give, or one
// cut short, is an error, never fewer pull requests or runs (R5, #4209).
//
// What it costs when this fails: the watch tells a builder of a run that has
// not ended, or reads a forge that is down as a repo with no pull requests.
func TestPulls(t *testing.T) { //nolint:paralleltest // serial: the fake gh is named through t.Setenv
	ctx := context.Background()
	fakeGh(t, "pulls.json")
	got, err := Reader{}.Pulls(ctx, "acme/shop")
	ended := time.Date(2026, 12, 5, 23, 40, 0, 0, time.UTC)
	want := []spec.Pull{
		{Repo: "acme/shop", Number: 63, Branch: "skein/builder-2-4209", HeadSHA: "9f3c2a1b7e5d", HeadMessage: "The shop takes cards\n\nWhy.\n\nSkein-Agent: builder-2", Runs: []spec.CIRun{
			{ID: "101", Name: "test", SHA: "9f3c2a1b7e5d", Status: "completed", Conclusion: "failure", Ended: ended, Jobs: []spec.Check{
				{Name: "test", State: "success", Conclusion: "success", HeadSHA: "9f3c2a1b7e5d", DetailsURL: "https://ci.example.com/runs/1"},
				{Name: "static", State: "failure", Conclusion: "failure", HeadSHA: "9f3c2a1b7e5d", DetailsURL: "https://ci.example.com/runs/2"},
			}},
			{ID: "102", Name: "release", SHA: "9f3c2a1b7e5d", Status: "in_progress", Jobs: []spec.Check{
				{Name: "build", State: "in_progress", HeadSHA: "9f3c2a1b7e5d", DetailsURL: "https://ci.example.com/runs/3"},
			}},
		}},
		{Repo: "acme/shop", Number: 64, Branch: "skein/builder", HeadSHA: "abc"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
	}

	fakeGh(t, "")
	if got, err := (Reader{}).Pulls(ctx, "acme/shop"); err == nil || got != nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("gh failed: %+v %v", got, err)
	}
	pr := func(suites string) string {
		return `{"data":{"repository":{"pullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":63,"headRefName":"b","headRefOid":"abc","commits":{"nodes":[{"commit":{"oid":"abc","checkSuites":` + suites + `}}]}}]}}}}`
	}
	for name, body := range map[string]string{
		"an answer that is not JSON":        `<html>`,
		"an answer with an error":           `{"errors":[{"message":"Could not resolve to a Repository"}]}`,
		"an answer with no repository":      `{"data":{"repository":null}}`,
		"a pull request with no head":       `{"data":{"repository":{"pullRequests":{"pageInfo":{},"nodes":[{"number":63}]}}}}`,
		"a next page with no cursor":        `{"data":{"repository":{"pullRequests":{"pageInfo":{"hasNextPage":true},"nodes":[]}}}}`,
		"check suites cut short":            pr(`{"totalCount":2,"nodes":[]}`),
		"check runs cut short":              pr(`{"totalCount":1,"nodes":[{"databaseId":1,"status":"COMPLETED","checkRuns":{"totalCount":2,"nodes":[{"name":"a","status":"COMPLETED","conclusion":"SUCCESS"}]}}]}`),
		"a check run with no name":          pr(`{"totalCount":1,"nodes":[{"databaseId":1,"status":"COMPLETED","checkRuns":{"totalCount":1,"nodes":[{"status":"COMPLETED","conclusion":"SUCCESS"}]}}]}`),
		"a check suite with no status":      pr(`{"totalCount":1,"nodes":[{"databaseId":1,"checkRuns":{"totalCount":1,"nodes":[{"name":"a","status":"COMPLETED","conclusion":"SUCCESS"}]}}]}`),
		"a page cursor GitHub never writes": `{"data":{"repository":{"pullRequests":{"pageInfo":{"hasNextPage":true,"endCursor":"a\" } } mutation {"},"nodes":[]}}}}`,
	} {
		fakeGhBody(t, body)
		if got, err := (Reader{}).Pulls(ctx, "acme/shop"); err == nil || got != nil {
			t.Errorf("%s read as %+v", name, got)
		}
	}
	fakeGhBody(t, `{"data":{"repository":{"pullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`)
	if got, err := (Reader{}).Pulls(ctx, "acme/shop"); err != nil || len(got) != 0 {
		t.Errorf("a repo with no open pull request: %+v %v", got, err)
	}
	for _, repo := range []string{"acme", "", "acme/shop\" } }", "-x/y"} {
		if _, err := (Reader{}).Pulls(ctx, repo); err == nil {
			t.Errorf("%q was read", repo)
		}
	}
}

// The query a page asks is one read the forge lets run: a GraphQL query, no
// mutation, its page cursor quoted.
//
// What it costs when this fails: every read of the CI runs is refused as a
// write, and no run's end is ever told.
func TestThePullsQueryIsARead(t *testing.T) {
	t.Parallel()
	for _, after := range []string{"", "Y3Vyc29yOjI="} {
		if why := readOnly([]string{"api", "graphql", "-f", "query=query { " + pullsQuery("acme", "shop", after) + " }"}); why != "" {
			t.Errorf("after %q: %s", after, why)
		}
	}
}
