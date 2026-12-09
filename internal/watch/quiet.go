package watch

// An agent quiet on live work: idle at its prompt for [notify]
// quiet_after while its folder holds work no remote has, or the branch it has
// out has an open pull request. Nothing wakes it, so its lead is told, once
// for each idle spell; the notice closes when the agent moves.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// QuietOnLive is the kind of a finding that an agent idles at its prompt
// while it holds live work.
const QuietOnLive = "quiet on live work"

// QuietReads are what Quiet reads an agent's live work through: skein's
// folders, git's status of the agent's folder, and the forge's open pull
// requests; a nil Forge reads none.
type QuietReads struct {
	Dirs  paths.Dirs
	Git   spec.Git
	Forge spec.Forge
	// After is [notify] quiet_after, and Now the round's time.
	After time.Duration
	Now   time.Time
}

// Quiet adds to found the findings for the agents idle at their prompt
// (State idle, since IdleSince) for After or longer that hold live work: a
// folder with changes no commit has or commits no remote has, else an open
// pull request of the branch it has out, each repo's pull requests read once
// and only when an agent is quiet. Each is told to the agent's lead, the
// operator where that is its lead, and dated by when it went idle. A folder
// git can't read is no live work (R5), and each repo whose pull requests
// could not be read is added to unread.
func Quiet(ctx context.Context, f *formation.Formation, agents map[string]Agent, r QuietReads, found []Finding, unread []string) ([]Finding, []string) {
	pulls := map[string][]spec.Pull{}
	for _, a := range f.Agents {
		w, ok := agents[a.Name]
		if !ok || w.State != contract.Idle || w.IdleSince.IsZero() || r.Now.Sub(w.IdleSince) < r.After {
			continue
		}
		live := r.live(ctx, f, a, pulls, &unread)
		if live == "" {
			continue
		}
		lead := a.Parent()
		if lead == formation.Operator {
			lead = ""
		}
		found = append(found, Finding{Agent: a.Name, Kind: QuietOnLive, Since: w.IdleSince, Lead: lead, Operator: lead == "",
			Detail: live + ", and nothing has moved it; it waits at its prompt"})
	}
	return found, unread
}

// live is what live work a holds, "" for none.
func (r QuietReads) live(ctx context.Context, f *formation.Formation, a formation.Agent, pulls map[string][]spec.Pull, unread *[]string) string {
	if r.Git == nil {
		return ""
	}
	dir, err := f.AgentDir(r.Dirs, a)
	if err != nil {
		return ""
	}
	w, err := r.Git.Status(ctx, dir)
	if err != nil {
		return ""
	}
	switch {
	case w.Dirty != nil && *w.Dirty > 0:
		return fmt.Sprintf("its folder holds %d changes no commit has", *w.Dirty)
	case w.Unpushed != nil && *w.Unpushed > 0:
		return fmt.Sprintf("its folder holds %d commits no remote has", *w.Unpushed)
	case r.Forge == nil || a.Repo == "" || w.Branch == "" || w.Branch == "HEAD":
		return ""
	}
	ps, read := pulls[a.Repo]
	if !read {
		ps, err = r.Forge.Pulls(ctx, a.Repo)
		if err != nil {
			*unread = append(*unread, "the open pull requests of "+a.Repo+", so no quiet agent's is told: "+err.Error())
		}
		pulls[a.Repo] = ps
	}
	for _, p := range ps {
		if p.Branch == w.Branch {
			return fmt.Sprintf("its pull request %s#%d (%s) is open", p.Repo, p.Number, p.Branch)
		}
	}
	return ""
}
