package doctor

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// acme is three agents in one repo and one in none.
func acme() logins.Roster {
	return logins.Roster{Project: "acme", Agents: []logins.Agent{
		{Name: "builder-1", Repo: "me/acme"}, {Name: "builder-2", Repo: "me/acme"}, {Name: "builder-3", Repo: "me/acme"}, {Name: "hub"},
	}}
}

// gitURL is a clone's address for repo, as cmd/skein gives it.
func gitURL(repo string) string { return "https://github.com/" + repo }

// reading is a git login that reads got for every repo, counting each read.
func reading(got spec.Tri, detail string, n *atomic.Int32) Repo {
	return func(_ context.Context, repo, _ string) access.Access {
		n.Add(1)
		return access.Access{Check: access.Git, Of: repo, Got: got, Detail: detail,
			Where: "the machine's git credential helper (osxkeychain) for github.com"}
	}
}

// A repo the login does not reach is one finding however many agents work
// in it (#571, G-603): doctor reads it once and holds back all three, and
// each of the three starts the plan makes is refused with doctor's own line,
// read once for the plan. The control: a reached repo is no finding and
// blocks no start.
//
// What it costs when this fails: a hundred agents print a hundred findings
// for one missing login, or the plan and doctor word it two ways and the
// operator mends the wrong thing.
func TestARepoTheLoginDoesNotReachIsOneFindingForEveryStart(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	read := reading(spec.No, "ls-remote: Authentication failed for 'https://github.com/me/acme/'", &n)
	repos, found := Repos(context.Background(), acme(), read, gitURL)
	if repos != 1 || len(found) != 1 || n.Load() != 1 {
		t.Fatalf("read %d repos %d times, with %d findings, want 1, 1 and 1: %+v", repos, n.Load(), len(found), found)
	}
	f := found[0]
	want := "git: me/acme: no access (ls-remote: Authentication failed for 'https://github.com/me/acme/'); where it's set: the machine's git credential helper (osxkeychain) for github.com"
	if f.Line != want || f.BlocksLine != "blocks: builder-1, builder-2, builder-3 (3)" || f.Unread || f.Fix == "" {
		t.Errorf("the finding:\n%+v\nwant the line %s", f, want)
	}

	n.Store(0)
	reach := NewReach(read)
	clone := []*workspace.Clone{{Repo: "me/acme", URL: gitURL("me/acme")}}
	for _, agent := range []string{"builder-1", "builder-2", "builder-3"} {
		if got, id := reach.Blocked(context.Background(), nil, clone); got != f.Line || id != "git: me/acme" {
			t.Errorf("%s's start is refused with %q (finding %q), want doctor's line %q (git: me/acme)", agent, got, id, f.Line)
		}
	}
	if n.Load() != 1 {
		t.Errorf("the plan read the login %d times for one repo, want 1", n.Load())
	}

	var none atomic.Int32
	if repos, found := Repos(context.Background(), acme(), reading(spec.Yes, "", &none), gitURL); repos != 1 || len(found) != 0 {
		t.Errorf("a reached repo: %d repos, findings %+v", repos, found)
	}
	if got, id := NewReach(reading(spec.Yes, "", &none)).Blocked(context.Background(), nil, clone); got != "" || id != "" {
		t.Errorf("a reached repo blocks a start: %q (finding %q)", got, id)
	}
}

// A login that could not be read is a finding that blocks as a missing one
// does and says what was not read (R5, R9): never a clean reading.
//
// What it costs when this fails: a remote that timed out reads as reached,
// and a hundred clones wait on it.
func TestAnUnreadLoginBlocksAndSaysWhatWasNotRead(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	read := reading(spec.Unread, "ls-remote did not answer within 15s", &n)
	_, found := Repos(context.Background(), acme(), read, gitURL)
	if len(found) != 1 || !found[0].Unread || found[0].Line != "git: me/acme: access not read (ls-remote did not answer within 15s); where it's set: the machine's git credential helper (osxkeychain) for github.com" {
		t.Fatalf("the unread finding: %+v", found)
	}
	clone := []*workspace.Clone{{Repo: "me/acme", URL: gitURL("me/acme")}}
	if got, _ := NewReach(read).Blocked(context.Background(), nil, clone); got != found[0].Line {
		t.Errorf("an unread login blocks with %q, want %q", got, found[0].Line)
	}
}

// A fetch git refused for want of a login is the finding of the repo it
// fetched, and no ls-remote is asked again for it (G-603).
//
// What it costs when this fails: a clone made before the login went is
// fetched, refused, and then reads as reached.
func TestARefusedFetchIsTheFindingWithNoSecondRead(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	denied := access.Access{Check: access.Git, Of: "me/acme", Got: spec.No, Detail: "fetch: Authentication failed"}
	got, id := NewReach(reading(spec.Yes, "", &n)).Blocked(context.Background(), &denied, nil)
	if got != "git: me/acme: no access (fetch: Authentication failed)" || id != "git: me/acme" || n.Load() != 0 {
		t.Errorf("a refused fetch blocks with %q after %d reads", got, n.Load())
	}
}
