package watch

// An agent quiet on live work: idle at its prompt for [notify]
// quiet_after while its folder holds work no remote has. Nothing wakes it, so
// its lead is told, once for each idle spell; the notice closes when the agent
// moves. It is read from git alone: an open pull request of the agent's branch
// is not asked of the forge, a query of the GitHub budget every agent on the
// machine shares (B-722).

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// QuietOnLive is the kind of a finding that an agent idles at its prompt
// while it holds live work.
const QuietOnLive = "quiet on live work"

// QuietReads are what Quiet reads an agent's live work through: skein's
// folders and git's status of the agent's folder.
type QuietReads struct {
	Dirs paths.Dirs
	Git  spec.Git
	// Of is the agents whose folder may be read, every agent's where it is
	// empty: another's live work is what an earlier round read of it.
	Of []string
	// After is [notify] quiet_after, and Now the round's time.
	After time.Duration
	Now   time.Time
}

// Quiet adds to found the findings for the agents idle at their prompt
// (State idle, since IdleSince) for After or longer that hold live work: a
// folder with changes no commit has or commits no remote has. Each is told to
// the agent's lead, the operator where that is its lead, and dated by when it
// went idle. A folder git can't read is no live work (R5). unread is the
// agents among them whose folder is not this round's to read (Of) and no
// round has read in this idle spell: neither with live work nor without.
func Quiet(ctx context.Context, f *formation.Formation, agents map[string]Agent, r QuietReads, found []Finding) (all []Finding, unread map[string]bool) {
	for _, a := range f.Agents {
		w, ok := agents[a.Name]
		if !ok || w.State != contract.Idle || w.IdleSince.IsZero() || r.Now.Sub(w.IdleSince) < r.After {
			continue
		}
		live, asked := r.liveKept(ctx, f, a, w.IdleSince)
		if !asked {
			if unread == nil {
				unread = map[string]bool{}
			}
			unread[a.Name] = true
			continue
		}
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

// quietLive is each agent folder's live work as read in its idle period,
// by folder: an agent changes its folder only while it works, so what one
// idle period read stands until the next begins, and a round with every
// agent at its prompt runs no git status for them.
//
//nolint:gochecknoglobals // the worker's own reads, guarded inside
var quietLive struct {
	sync.Mutex
	by map[string]quietRead
}

// quietRead is live work read in the idle period that began at since.
type quietRead struct {
	since time.Time
	live  string
}

// liveKept is live, read once for the idle period that began at since. A
// person who commits in an idle agent's folder is read at its next idle.
// asked is false where it was not read and is not this round's to read.
func (r QuietReads) liveKept(ctx context.Context, f *formation.Formation, a formation.Agent, since time.Time) (live string, asked bool) {
	key, err := f.AgentDir(r.Dirs, a)
	if err != nil {
		return "", true
	}
	quietLive.Lock()
	was, ok := quietLive.by[key]
	quietLive.Unlock()
	if ok && was.since.Equal(since) {
		return was.live, true
	}
	if len(r.Of) > 0 && !slices.Contains(r.Of, a.Name) {
		return "", false
	}
	live, read := r.live(ctx, f, a)
	if !read {
		return live, true
	}
	quietLive.Lock()
	defer quietLive.Unlock()
	if quietLive.by == nil {
		quietLive.by = map[string]quietRead{}
	}
	quietLive.by[key] = quietRead{since: since, live: live}
	return live, true
}

// live is what live work a holds, "" for none, and whether its folder
// was read: one that could not be read is read again at the next round.
func (r QuietReads) live(ctx context.Context, f *formation.Formation, a formation.Agent) (string, bool) {
	if r.Git == nil {
		return "", false
	}
	dir, err := f.AgentDir(r.Dirs, a)
	if err != nil {
		return "", false
	}
	w, err := r.Git.Status(ctx, dir)
	if err != nil {
		return "", false
	}
	switch {
	case w.Dirty != nil && *w.Dirty > 0:
		return fmt.Sprintf("its folder holds %d changes no commit has", *w.Dirty), true
	case w.Unpushed != nil && *w.Unpushed > 0:
		return fmt.Sprintf("its folder holds %d commits no remote has", *w.Unpushed), true
	}
	return "", true
}
