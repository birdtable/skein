package github

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The CI runs of a repo made since a time, and one run by its id, are read
// through gh api: each its id, workflow, branch or tag, commit, status,
// creation time and, once completed, its conclusion and when it last moved
// as its end, in REST's lower-case words. A run still going has no
// conclusion. An answer that counts more runs than it holds, one past the
// pages a read takes, or one gh could not give, is an error, never fewer
// runs or none (R5).
//
// What it costs when this fails: a wait on a release run reads a forge that
// is down, or a read cut at one page, as a run that never ended.
func TestRuns(t *testing.T) { //nolint:paralleltest // serial: the fake gh is named through t.Setenv
	ctx := context.Background()
	since := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	node := `{"id":7,"name":"release","head_branch":"v0.3.0","head_sha":"abc","status":"completed","conclusion":"SUCCESS","html_url":"https://ci.example.com/7","created_at":"2026-12-05T19:00:00Z","updated_at":"2026-12-05T19:30:00Z"}`
	fakeGhBody(t, `{"total_count":1,"workflow_runs":[`+node+`]}`)
	want := spec.CIRun{ID: "7", Name: "release", SHA: "abc", Status: "completed", Conclusion: "success", Branch: "v0.3.0", URL: "https://ci.example.com/7",
		Created: time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC), Ended: time.Date(2026, 12, 5, 19, 30, 0, 0, time.UTC)}
	got, err := Reader{}.Runs(ctx, "acme/shop", since)
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("%+v %v", got, err)
	}
	fakeGhBody(t, node)
	one, err := Reader{}.Run(ctx, "acme/shop", "7")
	if err != nil || !reflect.DeepEqual(one, want) {
		t.Fatalf("%+v %v", one, err)
	}
	fakeGhBody(t, strings.Replace(node, `"completed"`, `"in_progress"`, 1))
	if one, err := (Reader{}).Run(ctx, "acme/shop", "7"); err != nil || one.Done() || one.Conclusion != "" || !one.Ended.IsZero() {
		t.Errorf("a run going read as %+v %v", one, err)
	}

	for name, body := range map[string]string{
		"an answer that is not JSON":        `<html>`,
		"an answer with no count":           `{"workflow_runs":[` + node + `]}`,
		"runs cut short":                    `{"total_count":3,"workflow_runs":[` + node + `]}`,
		"more runs than it counts":          `{"total_count":0,"workflow_runs":[` + node + `]}`,
		"a run with no status":              `{"total_count":1,"workflow_runs":[{"id":7,"created_at":"2026-12-05T19:00:00Z"}]}`,
		"a run with no creation time":       `{"total_count":1,"workflow_runs":[{"id":7,"status":"completed"}]}`,
		"more runs than the pages can hold": `{"total_count":900,"workflow_runs":[` + node + `]}`,
	} {
		fakeGhBody(t, body)
		if got, err := (Reader{}).Runs(ctx, "acme/shop", since); err == nil || got != nil {
			t.Errorf("%s read as %+v %v", name, got, err)
		}
	}
	fakeGh(t, "")
	if got, err := (Reader{}).Runs(ctx, "acme/shop", since); err == nil || got != nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("gh failed: %+v %v", got, err)
	}
	if got, err := (Reader{}).Run(ctx, "acme/shop", "7"); err == nil || got.ID != "" {
		t.Errorf("gh failed: %+v %v", got, err)
	}
	for _, id := range []string{"", "7/../x", "v0.3.0", "-1"} {
		if _, err := (Reader{}).Run(ctx, "acme/shop", id); err == nil {
			t.Errorf("run %q was read", id)
		}
	}
	if _, err := (Reader{}).Runs(ctx, "not a repo", since); err == nil {
		t.Error("a repo that is none was read")
	}
}

// One page of a repo's runs is one call, cut to what a run is read from, and
// asked again by its version, whose unchanged answer is the page read before.
// A page may hold fewer runs than the repo has; one with no count, or with a
// run that says no status, is an error.
//
// What it costs when this fails: skein ci wait spends a counted call a turn
// for a list that did not change, or reads a broken answer as no runs.
func TestRunListIsOnePageAskedAgainByItsVersion(t *testing.T) { //nolint:paralleltest // serial: routed sets SKEIN_GH
	from, to := time.Date(2026, 12, 24, 4, 40, 0, 0, time.UTC), time.Date(2026, 12, 24, 4, 50, 0, 0, time.UTC)
	newest := "api repos/acme/shop/actions/runs?per_page=100 --jq " + listShape
	between := "api repos/acme/shop/actions/runs?per_page=100&created=2026-12-24T04:40:00Z..2026-12-24T04:50:00Z --jq " + listShape
	node := `{"id":7,"name":"test","status":"in_progress","created_at":"2026-12-24T04:40:00Z"}`
	asked := routed(t, map[string]ghAnswer{
		newest:                               {Head: "HTTP/2.0 200 OK\nEtag: \"a1\"\n", Out: `{"total_count":900,"workflow_runs":[` + node + `]}`},
		between:                              {Out: `{"workflow_runs":[]}`},
		newest + " -H If-None-Match: \"a1\"": {Head: "HTTP/2.0 304 Not Modified\n", Err: "unexpected end of JSON input", Code: 1},
	})
	r := New(isolate.TempDir(t))
	for range 2 {
		got, err := r.RunList(t.Context(), "acme/shop", time.Time{}, time.Time{})
		if err != nil || len(got) != 1 || got[0].ID != "7" || got[0].Done() {
			t.Fatalf("%+v %v", got, err)
		}
	}
	if got, err := r.RunList(t.Context(), "acme/shop", from, to); err == nil || got != nil {
		t.Errorf("a page with no count read as %+v %v", got, err)
	}
	if got := asked(); len(got) != 3 || !strings.Contains(got[1], "If-None-Match") {
		t.Errorf("gh was asked\n%s", strings.Join(got, "\n"))
	}
	if _, err := r.RunList(t.Context(), "not a repo", from, to); err == nil {
		t.Error("a repo that is none was read")
	}
}
