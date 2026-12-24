package github

// The CI runs of a repo, read through gh api, read only: the runs made since
// a time, one run by its id (spec.Forge), and one page of them (spec.RunLists).

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// runPages is the most pages of a hundred runs one read takes: past it the
// read is cut short and an error.
const runPages = 5

// runID is a run's id as the forge writes it.
var runID = regexp.MustCompile(`^[0-9]{1,18}$`)

// runNode is one workflow run in REST's answer.
type runNode struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Branch     string    `json:"head_branch"`
	SHA        string    `json:"head_sha"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	URL        string    `json:"html_url"`
	Created    time.Time `json:"created_at"`
	Updated    time.Time `json:"updated_at"`
}

// run is n as a spec.CIRun, with no jobs: it ended when it last moved.
func (n runNode) run(repo string) (spec.CIRun, error) {
	r := spec.CIRun{ID: strconv.FormatInt(n.ID, 10), Name: n.Name, SHA: n.SHA, Status: strings.ToLower(n.Status), Conclusion: strings.ToLower(n.Conclusion),
		Branch: n.Branch, Created: n.Created, URL: n.URL}
	if n.ID <= 0 || r.Status == "" || n.Created.IsZero() {
		return spec.CIRun{}, fmt.Errorf("gh answered for %s with a run that has no id, status or creation time", repo)
	}
	if r.Done() {
		r.Ended = n.Updated
	} else {
		r.Conclusion = ""
	}
	return r, nil
}

// Runs are the workflow runs of repo, owner/name, created at or after since,
// newest first. An answer cut short, with fewer runs than it counts or past
// runPages pages, or gh could not read, is an error, never fewer runs or
// none (R5).
func (r Reader) Runs(ctx context.Context, repo string, since time.Time) ([]spec.CIRun, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) {
		return nil, fmt.Errorf("%q is not a repo like owner/name", repo)
	}
	var out []spec.CIRun
	seen := map[string]bool{}
	for page := 1; page <= runPages; page++ {
		path := fmt.Sprintf("repos/%s/actions/runs?created=%%3E%%3D%s&per_page=100&page=%d", repo, since.UTC().Format("2006-01-02T15:04:05Z"), page)
		b, err := run(ctx, repo+"'s CI runs", "api", path)
		if err != nil {
			return nil, err
		}
		var v struct {
			Total *int      `json:"total_count"`
			Runs  []runNode `json:"workflow_runs"`
		}
		if err := json.Unmarshal(b, &v); err != nil || v.Total == nil {
			return nil, fmt.Errorf("gh answered for %s's CI runs with no runs", repo)
		}
		added := 0
		for _, n := range v.Runs {
			r, err := n.run(repo)
			if err != nil {
				return nil, err
			}
			if !seen[r.ID] {
				seen[r.ID] = true
				out = append(out, r)
				added++
			}
		}
		switch {
		case len(out) == *v.Total:
			return out, nil
		case len(out) > *v.Total:
			return nil, fmt.Errorf("gh answered for %s's CI runs with %d runs of %d", repo, len(out), *v.Total)
		case added == 0:
			return nil, fmt.Errorf("gh answered for %s's CI runs with %d of %d runs", repo, len(out), *v.Total)
		}
	}
	return nil, fmt.Errorf("gh answered for %s's CI runs with more than %d runs since %s, so some are unread", repo, runPages*100, since.UTC().Format(time.RFC3339))
}

var _ spec.RunLists = Reader{}

// listShape is what a page of runs keeps of GitHub's answer, which is about
// 1 MB whole: under keptBody, so the page is asked for again by its version.
const listShape = "{total_count,workflow_runs:[.workflow_runs[]|{id,name,head_branch,head_sha,status,conclusion,html_url,created_at,updated_at}]}"

// RunList is spec.RunLists': one page of repo's runs, in one call.
func (r Reader) RunList(ctx context.Context, repo string, from, to time.Time) ([]spec.CIRun, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) {
		return nil, fmt.Errorf("%q is not a repo like owner/name", repo)
	}
	path := "repos/" + repo + "/actions/runs?per_page=100"
	if !from.IsZero() || !to.IsZero() {
		const second = "2006-01-02T15:04:05Z"
		path += "&created=" + from.UTC().Format(second) + ".." + to.UTC().Format(second)
	}
	b, err := run(ctx, repo+"'s CI runs", "api", path, "--jq", listShape)
	if err != nil {
		return nil, err
	}
	var v struct {
		Total *int      `json:"total_count"`
		Runs  []runNode `json:"workflow_runs"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Total == nil {
		return nil, fmt.Errorf("gh answered for %s's CI runs with no runs", repo)
	}
	out := make([]spec.CIRun, 0, len(v.Runs))
	for _, n := range v.Runs {
		r, err := n.run(repo)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// Run is run id of repo, owner/name, as the forge says it now.
func (r Reader) Run(ctx context.Context, repo, id string) (spec.CIRun, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) {
		return spec.CIRun{}, fmt.Errorf("%q is not a repo like owner/name", repo)
	}
	if !runID.MatchString(id) {
		return spec.CIRun{}, fmt.Errorf("%q is not a CI run's id", id)
	}
	b, err := run(ctx, repo+"'s CI run "+id, "api", "repos/"+repo+"/actions/runs/"+id)
	if err != nil {
		return spec.CIRun{}, err
	}
	var n runNode
	if err := json.Unmarshal(b, &n); err != nil {
		return spec.CIRun{}, fmt.Errorf("gh answered for %s's CI run %s with no run", repo, id)
	}
	got, err := n.run(repo)
	if err != nil {
		return spec.CIRun{}, err
	}
	if got.ID != id {
		return spec.CIRun{}, fmt.Errorf("gh answered for %s's CI run %s with run %s", repo, id, got.ID)
	}
	return got, nil
}
