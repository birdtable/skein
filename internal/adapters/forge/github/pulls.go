package github

// A repo's open pull requests and the CI runs on each one's head, read
// through one gh api graphql query a page, read only (spec.Forge).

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

// The most a page asks for: pull requests, check suites on a head commit,
// and check runs in a suite. A connection longer than its page is an error,
// never a shorter list (R5); the pull requests page on.
const (
	pullsPage  = 50
	suitesPage = 10
	jobsPage   = 100
	// pullsPages is the most pages read: 500 open pull requests.
	pullsPages = 10
)

// cursorWord is a GraphQL page cursor as GitHub writes it.
var cursorWord = regexp.MustCompile(`^[A-Za-z0-9+/=:_-]+$`)

// Pulls are repo's open pull requests, owner/name, each its number, its
// head branch and commit, and the CI runs on its head commit with each
// job's conclusion. A check suite with no check run is an app's placeholder,
// not a run, and is left out. An answer gh could not give, or one cut short,
// is an error, never fewer pull requests or runs (R5).
func (r Reader) Pulls(ctx context.Context, repo string) ([]spec.Pull, error) {
	ctx = r.within(ctx)
	if !repoRef.MatchString(repo) {
		return nil, fmt.Errorf("%q is not a repo like owner/name", repo)
	}
	owner, name, _ := strings.Cut(repo, "/")
	var out []spec.Pull
	after := ""
	for range pullsPages {
		page, next, err := pullsAfter(ctx, repo, owner, name, after)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if next == "" {
			return out, nil
		}
		after = next
	}
	return nil, fmt.Errorf("%s has more than %d open pull requests, and gh read only that many", repo, pullsPage*pullsPages)
}

// pullsQuery is what one page of a repo's open pull requests, from after,
// asks inside its query { }.
func pullsQuery(owner, name, after string) string {
	from := ""
	if after != "" {
		from = fmt.Sprintf(", after: %q", after)
	}
	return fmt.Sprintf(`repository(owner: %q, name: %q) { pullRequests(states: OPEN, first: %d%s) { totalCount pageInfo { hasNextPage endCursor } `+
		`nodes { number headRefName headRefOid commits(last: 1) { nodes { commit { oid message `+
		`checkSuites(first: %d) { totalCount nodes { databaseId status conclusion updatedAt workflowRun { databaseId workflow { name } } `+
		`checkRuns(first: %d) { totalCount nodes { name status conclusion completedAt detailsUrl } } } } } } } } } }`,
		owner, name, pullsPage, from, suitesPage, jobsPage)
}

// pullsAnswer is the query's answer.
type pullsAnswer struct {
	Data *struct {
		Repository *struct {
			PullRequests *struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []pullNode `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// pullNode is one pull request in the answer: its head and the check suites
// on its last commit.
type pullNode struct {
	Number  int    `json:"number"`
	Branch  string `json:"headRefName"`
	HeadSHA string `json:"headRefOid"`
	Commits struct {
		Nodes []struct {
			Commit struct {
				OID     string `json:"oid"`
				Message string `json:"message"`
				Suites  struct {
					Total int     `json:"totalCount"`
					Nodes []suite `json:"nodes"`
				} `json:"checkSuites"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
}

// pull is n as repo's spec.Pull, each check suite with a check run a run,
// and the head commit's message where the last commit is the head.
func (n pullNode) pull(repo string) (spec.Pull, error) {
	if n.Number <= 0 || n.HeadSHA == "" {
		return spec.Pull{}, fmt.Errorf("gh answered for %s with a pull request that has no number or head", repo)
	}
	p := spec.Pull{Repo: repo, Number: n.Number, Branch: n.Branch, HeadSHA: n.HeadSHA}
	for _, c := range n.Commits.Nodes {
		if c.Commit.OID == n.HeadSHA {
			p.HeadMessage = c.Commit.Message
		}
		if c.Commit.Suites.Total > len(c.Commit.Suites.Nodes) {
			return spec.Pull{}, fmt.Errorf("gh answered for %s#%d with %d of %d check suites", repo, n.Number, len(c.Commit.Suites.Nodes), c.Commit.Suites.Total)
		}
		for _, s := range c.Commit.Suites.Nodes {
			r, err := s.run(c.Commit.OID)
			if err != nil {
				return spec.Pull{}, fmt.Errorf("gh answered for %s#%d %w", repo, n.Number, err)
			}
			if len(r.Jobs) > 0 {
				p.Runs = append(p.Runs, r)
			}
		}
	}
	return p, nil
}

// suite is one check suite on a commit: an Actions run when workflowRun
// says so.
type suite struct {
	ID          int64     `json:"databaseId"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	UpdatedAt   time.Time `json:"updatedAt"`
	WorkflowRun *struct {
		ID       int64 `json:"databaseId"`
		Workflow *struct {
			Name string `json:"name"`
		} `json:"workflow"`
	} `json:"workflowRun"`
	Runs struct {
		Total int `json:"totalCount"`
		Nodes []struct {
			Name        string    `json:"name"`
			Status      string    `json:"status"`
			Conclusion  string    `json:"conclusion"`
			CompletedAt time.Time `json:"completedAt"`
			DetailsURL  string    `json:"detailsUrl"`
		} `json:"nodes"`
	} `json:"checkRuns"`
}

// pullsAfter is one page of repo's open pull requests from after, and the
// cursor of the next page, "" when this was the last.
func pullsAfter(ctx context.Context, repo, owner, name, after string) ([]spec.Pull, string, error) {
	if after != "" && !cursorWord.MatchString(after) {
		return nil, "", fmt.Errorf("gh answered for %s's pull requests with a page cursor %q", repo, after)
	}
	b, err := run(ctx, repo+"'s open pull requests", "api", "graphql", "-f", "query=query { "+pullsQuery(owner, name, after)+" }")
	if err != nil {
		return nil, "", err
	}
	var v pullsAnswer
	switch {
	case json.Unmarshal(b, &v) != nil:
		return nil, "", fmt.Errorf("gh answered for %s's pull requests with no JSON", repo)
	case len(v.Errors) > 0:
		return nil, "", fmt.Errorf("gh answered for %s's pull requests with an error: %s", repo, v.Errors[0].Message)
	case v.Data == nil || v.Data.Repository == nil || v.Data.Repository.PullRequests == nil:
		return nil, "", fmt.Errorf("gh answered for %s with no pull requests", repo)
	}
	prs := v.Data.Repository.PullRequests
	out := make([]spec.Pull, 0, len(prs.Nodes))
	for _, n := range prs.Nodes {
		p, err := n.pull(repo)
		if err != nil {
			return nil, "", err
		}
		out = append(out, p)
	}
	if !prs.PageInfo.HasNextPage {
		return out, "", nil
	}
	if prs.PageInfo.EndCursor == "" {
		return nil, "", fmt.Errorf("gh answered for %s's pull requests with a next page and no cursor", repo)
	}
	return out, prs.PageInfo.EndCursor, nil
}

// run is s as a spec.CIRun on the commit sha, in REST's lower-case words. It
// ended when the last of its jobs completed, or when the suite last moved
// where no job says.
func (s suite) run(sha string) (spec.CIRun, error) {
	if s.Runs.Total > len(s.Runs.Nodes) {
		return spec.CIRun{}, fmt.Errorf("with %d of %d check runs in a suite", len(s.Runs.Nodes), s.Runs.Total)
	}
	r := spec.CIRun{ID: "suite-" + strconv.FormatInt(s.ID, 10), SHA: sha, Status: strings.ToLower(s.Status), Conclusion: strings.ToLower(s.Conclusion)}
	if s.WorkflowRun != nil && s.WorkflowRun.ID > 0 {
		r.ID = strconv.FormatInt(s.WorkflowRun.ID, 10)
		if s.WorkflowRun.Workflow != nil {
			r.Name = s.WorkflowRun.Workflow.Name
		}
	}
	if s.ID <= 0 || r.Status == "" {
		return spec.CIRun{}, fmt.Errorf("with a check suite that has no id or status")
	}
	for _, j := range s.Runs.Nodes {
		c := spec.Check{Name: j.Name, Conclusion: strings.ToLower(j.Conclusion), HeadSHA: sha, DetailsURL: j.DetailsURL}
		c.State = c.Conclusion
		if c.State == "" {
			c.State = strings.ToLower(j.Status)
		}
		if c.Name == "" || c.State == "" {
			return spec.CIRun{}, fmt.Errorf("with a check run that has no name or state")
		}
		if j.CompletedAt.After(r.Ended) {
			r.Ended = j.CompletedAt
		}
		r.Jobs = append(r.Jobs, c)
	}
	if !r.Done() {
		r.Conclusion, r.Ended = "", time.Time{}
	} else if r.Ended.IsZero() {
		r.Ended = s.UpdatedAt
	}
	return r, nil
}
