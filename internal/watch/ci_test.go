package watch

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/identity"
	"github.com/birdtable/skein/internal/domain/identity/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// standinForge is a forge whose Pulls answers pulls by repo, or err; it
// answers nothing else.
type standinForge struct {
	pulls map[string][]spec.Pull
	err   error
	asked []string
	// runs are the repo's runs Runs answers from, those created since the
	// time it is asked for, and runErr what it fails with; sinces are the
	// times it was asked for, one a read.
	runs   []spec.CIRun
	runErr error
	sinces []time.Time
}

func (f *standinForge) Pulls(_ context.Context, repo string) ([]spec.Pull, error) {
	f.asked = append(f.asked, repo)
	if f.err != nil {
		return nil, f.err
	}
	return f.pulls[repo], nil
}
func (*standinForge) State(context.Context, string) (string, error) { return "", spec.ErrNotBuilt }
func (*standinForge) DefaultBranch(context.Context, string) (string, error) {
	return "", spec.ErrNotBuilt
}
func (*standinForge) Protection(context.Context, string, string) (spec.Protection, error) {
	return spec.Protection{}, spec.ErrNotBuilt
}
func (*standinForge) Reviews(context.Context, string) ([]spec.Review, error) {
	return nil, spec.ErrNotBuilt
}
func (*standinForge) RunLog(context.Context, string, string, string) (spec.RunLogFile, error) {
	return spec.RunLogFile{}, spec.ErrNotBuilt
}
func (*standinForge) PutRunLog(context.Context, spec.RunLogPut) (string, error) {
	return "", spec.ErrNotBuilt
}
func (f *standinForge) Runs(_ context.Context, _ string, since time.Time) ([]spec.CIRun, error) {
	f.sinces = append(f.sinces, since)
	if f.runErr != nil {
		return nil, f.runErr
	}
	var out []spec.CIRun
	for _, r := range f.runs {
		if !r.Created.Before(since) {
			out = append(out, r)
		}
	}
	return out, nil
}
func (*standinForge) Run(context.Context, string, string) (spec.CIRun, error) {
	return spec.CIRun{}, spec.ErrNotBuilt
}
func (*standinForge) Checks(context.Context, string, string) ([]spec.Check, error) {
	return nil, spec.ErrNotBuilt
}

// A CI run that ends on a fleet pull request's head is told once to the
// agent that pushed it and once to its lead, each note carrying the run's
// id, its commit and each job's conclusion (#4209). A run on a commit the
// pull request no longer has at its head, a run still going and a pull
// request no roster agent pushed are told to no one; a second round tells
// nothing again, nor does one after a round whose forge could not be read,
// which says so and tells nothing (R9).
//
// What it costs when this fails: a builder whose CI run ended sleeps on it
// until the idle alarm reaches the hub, 15 to 30 minutes a run, or is told
// of the same run every round.
func TestACIRunsEndIsToldOnceToItsBuilderAndItsLead(t *testing.T) {
	t.Parallel()
	ended := time.Date(2026, 12, 5, 23, 40, 0, 0, time.UTC)
	head, old := "9f3c2a1b7e5d40c8a1f2e3d4c5b6a79800112233", "1111111111111111111111111111111111111111"
	f := &formation.Formation{Agents: []formation.Agent{
		{Name: "hub", Repo: "acme/fleet"},
		{Name: "lead-b", ReportsTo: "hub", Repo: "acme/shop"},
		{Name: "builder", ReportsTo: "lead-b", Repo: "acme/shop"},
		{Name: "builder-2", ReportsTo: "lead-b", Repo: "acme/shop"},
	}}
	jobs := []spec.Check{{Name: "test", State: "success", Conclusion: "success"}, {Name: "static", State: "failure", Conclusion: "failure"}}
	forge := &standinForge{pulls: map[string][]spec.Pull{"acme/shop": {
		{Repo: "acme/shop", Number: 63, Branch: "skein/builder-2-4209", HeadSHA: head, Runs: []spec.CIRun{
			{ID: "101", Name: "test", SHA: head, Status: "completed", Conclusion: "failure", Ended: ended, Jobs: jobs},
			{ID: "100", Name: "test", SHA: old, Status: "completed", Conclusion: "success", Ended: ended.Add(-time.Minute), Jobs: jobs},
			{ID: "102", Name: "release", SHA: head, Status: "in_progress", Jobs: []spec.Check{{Name: "build", State: "in_progress"}}},
		}},
		{Repo: "acme/shop", Number: 64, Branch: "dependabot/go_modules/x", HeadSHA: head, Runs: []spec.CIRun{
			{ID: "103", SHA: head, Status: "completed", Conclusion: "success", Ended: ended, Jobs: jobs},
		}},
	}}}
	type note struct{ to, text string }
	var posted []note
	now := ended.Add(3 * time.Minute)
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return now },
		Post: func(_ paths.Dirs, _, to string, n spec.InboxNote) error {
			posted = append(posted, note{to, n.Text})
			return nil
		}}
	round := func() []string {
		t.Helper()
		found, unread := CI(context.Background(), forge, f, nil, now)
		if _, err := Round(context.Background(), "acme", found, d); err != nil {
			t.Fatal(err)
		}
		return unread
	}

	if unread := round(); len(unread) != 0 {
		t.Fatalf("unread: %v", unread)
	}
	if !slices.Equal(forge.asked, []string{"acme/fleet", "acme/shop"}) {
		t.Errorf("the forge was asked for %v, want each repo the roster names once", forge.asked)
	}
	var to []string
	for _, n := range posted {
		to = append(to, n.to)
		for _, want := range []string{"acme/shop#63", "run 101", "9f3c2a1b7", "ended failure", "test success", "static failure"} {
			if !strings.Contains(n.text, want) {
				t.Errorf("the note to %s does not say %q: %s", n.to, want, n.text)
			}
		}
		for _, not := range []string{"run 100", "run 102", "run 103"} {
			if strings.Contains(n.text, not) {
				t.Errorf("the note to %s tells of %s: %s", n.to, not, n.text)
			}
		}
	}
	if slices.Sort(to); !slices.Equal(to, []string{"builder-2", "lead-b"}) {
		t.Fatalf("told %v, want builder-2 and lead-b once each: %+v", to, posted)
	}

	posted = nil
	now = now.Add(time.Minute)
	round()
	if len(posted) != 0 {
		t.Errorf("a second round told again: %+v", posted)
	}

	forge.err = errors.New("gh could not read acme/shop's open pull requests: HTTP 502")
	now = now.Add(time.Minute)
	if unread := round(); len(unread) != 2 || !strings.Contains(unread[1], "acme/shop: gh could not read") {
		t.Errorf("an unreadable forge read as %v", unread)
	}
	forge.err = nil
	now = now.Add(time.Minute)
	round()
	if len(posted) != 0 {
		t.Errorf("a round after an unread one told again: %+v", posted)
	}
}

// A run is told only within CIWindow of its end, and its marks are kept as
// long: one older is news to no one, and a watch started later does not
// tell a day of runs at once.
//
// What it costs when this fails: a watch that starts tells every builder of
// every run that ever ended on its open pull requests.
func TestARunOlderThanTheWindowIsNotTold(t *testing.T) {
	t.Parallel()
	ended := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	f := &formation.Formation{Agents: []formation.Agent{{Name: "builder-2", ReportsTo: "lead-b", Repo: "acme/shop"}}}
	forge := &standinForge{pulls: map[string][]spec.Pull{"acme/shop": {{Repo: "acme/shop", Number: 63, Branch: "skein/builder-2", HeadSHA: "abc", Runs: []spec.CIRun{
		{ID: "101", SHA: "abc", Status: "completed", Conclusion: "success", Ended: ended, Jobs: []spec.Check{{Name: "test", State: "success"}}},
	}}}}}
	if found, _ := CI(context.Background(), forge, f, nil, ended.Add(CIWindow)); len(found) != 0 {
		t.Errorf("a run CIWindow old was found: %+v", found)
	}
	found, _ := CI(context.Background(), forge, f, nil, ended.Add(CIWindow-time.Minute))
	if len(found) != 1 || !slices.Equal(found[0].told(), []string{"lead-b", "builder-2"}) {
		t.Fatalf("found %+v", found)
	}
	key := found[0].Key() + "|lead"
	if !ciKept(key, ended.Add(CIWindow-time.Second)) || ciKept(key, ended.Add(CIWindow)) {
		t.Errorf("%s is kept outside the window or dropped inside it", key)
	}
}

// A pull request whose branch is named from no agent's is the one pushed by
// the agent of its repo whose folder has that branch out, each folder read
// once a round; two agents with it out, or none, tell no one (#4209).
//
// What it costs when this fails: a fleet whose agents name their branches
// for their tickets is never told a run ended, or one agent is woken for
// another's.
func TestAPullRequestIsTheAgentsWhoseFolderHasItsBranchOut(t *testing.T) {
	t.Parallel()
	ended := time.Date(2026, 12, 5, 23, 40, 0, 0, time.UTC)
	f := &formation.Formation{Agents: []formation.Agent{
		{Name: "builder-a", ReportsTo: "lead-a", Repo: "acme/files"},
		{Name: "builder-b", ReportsTo: "lead-a", Repo: "acme/files"},
		{Name: "builder-c", ReportsTo: "lead-a", Repo: "acme/files"},
		{Name: "builder-d", ReportsTo: "lead-c", Repo: "acme/console"},
	}}
	run := func(id string) []spec.CIRun {
		return []spec.CIRun{{ID: id, SHA: "abc", Status: "completed", Conclusion: "success", Ended: ended, Jobs: []spec.Check{{Name: "test", State: "success"}}}}
	}
	forge := &standinForge{pulls: map[string][]spec.Pull{"acme/files": {
		{Repo: "acme/files", Number: 131, Branch: "500-changelog", HeadSHA: "abc", Runs: run("201")},
		{Repo: "acme/files", Number: 133, Branch: "shared", HeadSHA: "abc", Runs: run("202")},
		{Repo: "acme/files", Number: 134, Branch: "nobodys", HeadSHA: "abc", Runs: run("203")},
		{Repo: "acme/files", Number: 135, Branch: "console-work", HeadSHA: "abc", Runs: run("204")},
	}}}
	reads := map[string]int{}
	out := map[string]string{"builder-a": "500-changelog", "builder-b": "shared", "builder-c": "shared", "builder-d": "console-work"}
	found, unread := CI(context.Background(), forge, f, func(_ context.Context, a formation.Agent) string { reads[a.Name]++; return out[a.Name] }, ended.Add(time.Minute))
	if len(unread) != 0 || len(found) != 1 || found[0].Agent != "builder-a" || found[0].Lead != "lead-a" || !strings.Contains(found[0].Detail, "#131") {
		t.Fatalf("found %+v, unread %v", found, unread)
	}
	for name, n := range reads {
		if n != 1 || name == "builder-d" {
			t.Errorf("%s's folder was read %d times", name, n)
		}
	}
}

// statusGit is a git whose Status answers by folder, and fails for any other.
type statusGit struct {
	spec.Git
	at map[string]spec.Worktree
}

func (g statusGit) Status(_ context.Context, dir string) (spec.Worktree, error) {
	if w, ok := g.at[dir]; ok {
		return w, nil
	}
	return spec.Worktree{}, errors.New("not a worktree")
}

// An agent's folder has out the branch git's status names; a detached head,
// a folder git cannot read and no git at all have none (#4209).
//
// What it costs when this fails: a reviewer's detached checkout of a pull
// request's head counts as having its branch out, and the run's end is told
// to no one, or to the reviewer.
func TestAFoldersBranchIsWhatGitsStatusNames(t *testing.T) {
	t.Parallel()
	ctx, dir := context.Background(), t.TempDir()
	f := &formation.Formation{Project: "acme"}
	at := func(name string) formation.Agent { return formation.Agent{Name: name, Dir: dir + "/" + name} }
	git := statusGit{at: map[string]spec.Worktree{dir + "/builder-a": {Branch: "500-changelog"}, dir + "/reviewer-a": {Branch: "HEAD"}}}
	out := FolderBranch(paths.Dirs{State: t.TempDir(), Data: t.TempDir()}, f, git)
	for name, want := range map[string]string{"builder-a": "500-changelog", "reviewer-a": "", "builder-b": ""} {
		if got := out(ctx, at(name)); got != want {
			t.Errorf("%s has %q out, want %q", name, got, want)
		}
	}
	if got := FolderBranch(paths.Dirs{}, f, nil)(ctx, at("builder-a")); got != "" {
		t.Errorf("no git read %q", got)
	}
}

// The head commit's Skein-Agent trailer says who pushed a pull request ahead
// of its branch's name and of whose folder has the branch out: an agent that
// moved its folder off the branch after pushing is still told. A trailer
// naming no roster agent falls through to the branch's name, then to the
// folders (#4209).
//
// What it costs when this fails: a builder that started its next ticket
// before its run ended is never told, and only its lead hears of it.
func TestTheHeadCommitsTrailerSaysWhoPushedFirst(t *testing.T) {
	t.Parallel()
	ended := time.Date(2026, 12, 5, 23, 40, 0, 0, time.UTC)
	f := &formation.Formation{Agents: []formation.Agent{
		{Name: "builder-a", ReportsTo: "lead-a", Repo: "acme/files"},
		{Name: "builder-b", ReportsTo: "lead-a", Repo: "acme/files"},
		{Name: "builder-c", ReportsTo: "lead-a", Repo: "acme/files"},
	}}
	pull := func(n int, branch, message string) spec.Pull {
		return spec.Pull{Repo: "acme/files", Number: n, Branch: branch, HeadSHA: "abc", HeadMessage: message, Runs: []spec.CIRun{
			{ID: fmt.Sprint(200 + n), SHA: "abc", Status: "completed", Conclusion: "success", Ended: ended, Jobs: []spec.Check{{Name: "test", State: "success"}}}}}
	}
	forge := &standinForge{pulls: map[string][]spec.Pull{"acme/files": {
		pull(1, "500-changelog", "The changelog\n\nSkein-Agent: builder-b\nSkein-Item: acme/files#500"),
		pull(2, "skein/builder-c-12", "Writes are atomic\n\nSkein-Agent: ghost"),
		pull(3, "501-trust", "Trust is read\n\nskein-agent: nobody"),
	}}}
	out := map[string]string{"builder-a": "500-changelog", "builder-b": "502-next", "builder-c": "501-trust"}
	found, _ := CI(context.Background(), forge, f, func(_ context.Context, a formation.Agent) string { return out[a.Name] }, ended.Add(time.Minute))
	got := map[string]string{}
	for _, x := range found {
		pr, _, _ := strings.Cut(x.Detail, " ")
		got[pr] = x.Agent
	}
	want := map[string]string{"acme/files#1": "builder-b", "acme/files#2": "builder-c", "acme/files#3": "builder-c"}
	if !maps.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
}

// The watch reads a commit's Skein-Agent trailer as domain/identity does,
// message for message.
//
// What it costs when this fails: identity's rule for a trailer changes and
// the watch tells a run's end to an agent identity would not name.
func TestTheWatchReadsTheAgentTrailerAsIdentityDoes(t *testing.T) {
	t.Parallel()
	for _, m := range []string{
		"", "One line", "Subject\n\nSkein-Agent: builder-b", "Subject\n\nskein-agent:  builder-b \n",
		"Subject\n\nSkein-Agent: builder-b\n\nA later paragraph", "Subject\n\nSkein-Item: x\nSkein-Agent: a\nSkein-Agent: b",
		"Subject\r\n\r\nSkein-Agent: builder-c\r\n", "Subject\n\n Skein-Agent: indented", "Subject\n\nSkein-Agents: no",
		"Subject\n\nSkein-Agent:", identity.Render(contract.Identity{Agent: "builder-2", Session: "s", Item: "acme/shop#1"}),
	} {
		if got, want := trailerAgent(m), identity.Parse(m).Agent; got != want {
			t.Errorf("%q: the watch reads %q, identity %q", m, got, want)
		}
	}
}
