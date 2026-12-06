package doctor

// A-1 of doctor's table (G-603, #571): the machine's git login reaches each
// roster repo. A repo it does not reach is one finding, however many agents
// work in it: doctor prints it once, naming the repo and where the login is
// set, and every start that needs the repo is refused with the same line.
// The reading is handed in: gitread's bounded ls-remote, which cmd/skein's
// commands wire, or a test's.

import (
	"context"
	"slices"
	"sync"

	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/domain/words/contract"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// A Repo is the git login's reading of repo at the URL a clone of it
// fetches from.
type Repo func(ctx context.Context, repo, url string) access.Access

// Repos reads the git login through read for every repo the roster f names,
// side by side, each at url's address for it, and is how many it read and
// one finding for each it did not reach, holding back every agent that works
// in it, in the roster's order.
func Repos(ctx context.Context, f logins.Roster, read Repo, url func(repo string) string) (int, []logins.Finding) {
	var repos []string
	agents := map[string][]string{}
	for _, a := range f.Agents {
		if a.Repo == "" {
			continue
		}
		if !slices.Contains(repos, a.Repo) {
			repos = append(repos, a.Repo)
		}
		agents[a.Repo] = append(agents[a.Repo], a.Name)
	}
	got := make([]access.Access, len(repos))
	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() { got[i] = read(ctx, repo, url(repo)) })
	}
	wg.Wait()
	out := []logins.Finding{}
	for i, a := range got {
		if d, missing := logins.Of(f, a, agents[repos[i]]); missing {
			out = append(out, d)
		}
	}
	return len(repos), out
}

// Reach is, for the starts of one plan, each repo's finding through read,
// read once per repo: none where the login reaches it.
type Reach struct {
	read  Repo
	found map[string]contract.Finding
}

// NewReach reads through read.
func NewReach(read Repo) Reach { return Reach{read: read, found: map[string]contract.Finding{}} }

// Blocked is the line that holds back a start needing cs and its finding's
// id, both "" when none: the reading of a fetch git refused (denied), else
// each clone's repo, read first, since a clone needs the remote. It is the
// line doctor prints for the repo, never a second wording.
func (r Reach) Blocked(ctx context.Context, denied *access.Access, cs []*workspace.Clone) (line, id string) {
	if denied != nil {
		f, _ := words.Of(*denied)
		return f.Line(), f.ID()
	}
	for _, c := range cs {
		f, ok := r.found[c.Repo]
		if !ok {
			f, _ = words.Of(r.read(ctx, c.Repo, c.URL))
			r.found[c.Repo] = f
		}
		if f.Check != "" {
			return f.Line(), f.ID()
		}
	}
	return "", ""
}
