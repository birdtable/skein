package spec

import (
	"context"
	"errors"
	"time"
)

// A Forge is where a project's code and tickets live, reached only through
// this interface: gh's, in adapters/forge/github, today. State,
// DefaultBranch, Protection, Reviews, Checks, Pulls, Runs, Run and RunLog
// read; PutRunLog is its one write, a run log's line (#4694). A forge with
// no write answers PutRunLog with ErrNotBuilt.
type Forge interface {
	// State is a ticket's state, owner/repo#123, as one word to keep and
	// compare later: "open|v0.2.1", "closed|".
	State(ctx context.Context, ticket string) (string, error)
	// DefaultBranch is the branch a repo, owner/name, builds from.
	DefaultBranch(ctx context.Context, repo string) (string, error)
	// Protection is what a repo's branch requires before a merge.
	Protection(ctx context.Context, repo, branch string) (Protection, error)
	// Reviews are a pull request's reviews, owner/repo#123.
	Reviews(ctx context.Context, pr string) ([]Review, error)
	// Checks are the checks run on a repo's ref.
	Checks(ctx context.Context, repo, ref string) ([]Check, error)
	// Pulls are a repo's open pull requests, each with the CI runs on its
	// head commit (#4209).
	Pulls(ctx context.Context, repo string) ([]Pull, error)
	// Runs are the CI runs of a repo created at or after since, on any ref
	// or none: a read cut short is an error, never fewer runs (#3591).
	Runs(ctx context.Context, repo string, since time.Time) ([]CIRun, error)
	// Run is one CI run of a repo, by the forge's id for it.
	Run(ctx context.Context, repo, id string) (CIRun, error)
	// RunLog is file in repo, owner/name, at commit, a full commit sha, or
	// at the default branch's head commit where commit is "": read at the
	// commit, never at the branch's name, which can be served old.
	RunLog(ctx context.Context, repo, file, commit string) (RunLogFile, error)
	// PutRunLog writes p to its repo's default branch over the version it
	// was read at, and is the commit it made. A file outside p's runs
	// folder is refused before anything is sent; a file that moved is
	// ErrRunLogMoved; any other refusal is named as the forge said it.
	PutRunLog(ctx context.Context, p RunLogPut) (commit string, err error)
}

// ErrNotBuilt is a question skein does not answer: a Forge question its
// version does not answer, or a launcher call whose commands are known but
// whose answer skein does not read (launcher.go).
var ErrNotBuilt = errors.New("not built")

// Protection is a branch's rules before a merge: the reviews and the checks
// it requires. A rule the forge did not say is nil, unread, never 0 or
// none; Unread is why the protection could not be read at all.
type Protection struct {
	// Reviews is how many approving reviews a merge needs: nil when the
	// protection names no review rule, 0 when it names one needing none.
	Reviews *int
	// Checks are the status checks a merge needs: nil when the protection
	// names no check rule, empty when it names one needing none.
	Checks []string
	// Unread is why the protection could not be read, "" when it was.
	Unread string
}

// A Review is one review of a pull request: who, and its state as the
// forge says it (APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED).
type Review struct {
	Author string
	State  string
}

// A Check is one check run on a ref: its name, its State, the commit it ran
// on and where to read it. State is how it ended (success, failure, ...) and,
// for a run that has not ended, the status it is in (queued, in_progress),
// never empty and never a pass; Conclusion is the forge's own conclusion, ""
// until the run ends.
type Check struct {
	Name       string
	State      string
	Conclusion string
	HeadSHA    string
	DetailsURL string
}

// A Pull is one open pull request of Repo, owner/name: its number, the
// branch it is pushed from, the commit at its head, that commit's message
// (where its trailers are) and the CI runs on that commit.
type Pull struct {
	Repo        string
	Number      int
	Branch      string
	HeadSHA     string
	HeadMessage string
	Runs        []CIRun
}

// A CIRun is one CI run on a commit: the forge's id for it, the workflow it
// ran, the commit, its Status (queued, in_progress, completed) and, once
// completed, its Conclusion and when it Ended. Jobs are its check runs, each
// a Check with its own conclusion. A run that has not ended has no
// Conclusion, never a pass.
type CIRun struct {
	ID         string
	Name       string
	SHA        string
	Status     string
	Conclusion string
	Ended      time.Time
	Jobs       []Check
	// Branch is the branch or tag the run was made for, Created when the
	// forge made it and URL where to read it: set by Runs and Run, which read
	// no jobs (#3591).
	Branch  string
	Created time.Time
	URL     string
}

// Done is whether the run has ended.
func (r CIRun) Done() bool { return r.Status == "completed" }
