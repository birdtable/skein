package watch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An agent idle at its prompt for quiet_after while it holds live work, work
// no remote has or an open pull request of its branch, is told to its lead
// once a spell; within quiet_after, at work, with no live work, or with a
// folder git can't read, it is not. A second round tells nothing, and a new idle spell,
// after the agent moved, is told again.
//
// What it costs when this fails: an agent stops mid-ticket at its prompt
// with its work unpushed and nobody is told all night, as the hub's session
// cron had to catch by hand, or its lead is told every round.
func TestAQuietAgentOnLiveWorkIsToldToItsLeadOnceASpell(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
	f := &formation.Formation{Project: "acme", Agents: []formation.Agent{
		{Name: "dirty", ReportsTo: "lead-b", Repo: "acme/shop"},
		{Name: "unpushed", ReportsTo: "lead-b", Repo: "acme/shop"},
		{Name: "reviewing", Repo: "acme/shop"},
		{Name: "clean", ReportsTo: "lead-b", Repo: "acme/shop"},
		{Name: "fresh", ReportsTo: "lead-b", Repo: "acme/shop"},
		{Name: "unread", ReportsTo: "lead-b", Repo: "acme/shop"},
		{Name: "busy", ReportsTo: "lead-b", Repo: "acme/shop"},
	}}
	n := func(i int) *int { return &i }
	at := map[string]spec.Worktree{}
	for name, w := range map[string]spec.Worktree{
		"dirty":     {Branch: "skein/dirty", Dirty: n(2), Unpushed: n(0)},
		"unpushed":  {Branch: "skein/unpushed", Dirty: n(0), Unpushed: n(1)},
		"reviewing": {Branch: "skein/reviewing", Dirty: n(0), Unpushed: n(0)},
		"clean":     {Branch: "skein/clean", Dirty: n(0), Unpushed: n(0)},
		"fresh":     {Branch: "skein/fresh", Dirty: n(3), Unpushed: n(0)},
		"busy":      {Branch: "skein/busy", Dirty: n(3), Unpushed: n(0)},
	} {
		a, _ := f.Agent(name)
		dir, err := f.AgentDir(d, a)
		if err != nil {
			t.Fatal(err)
		}
		at[dir] = w
	}
	forge := &standinForge{pulls: map[string][]spec.Pull{"acme/shop": {{Repo: "acme/shop", Number: 70, Branch: "skein/reviewing"}}}}
	now := t0.Add(time.Hour)
	reads := QuietReads{Dirs: d, Git: statusGit{at: at}, Forge: forge, After: 30 * time.Minute, Now: now}
	spell := now.Add(-40 * time.Minute)
	idle := func(at map[string]time.Time) map[string]Agent {
		out := map[string]Agent{}
		for n, since := range at {
			out[n] = Agent{Name: n, State: contract.Idle, IdleSince: since}
		}
		return out
	}
	agents := idle(map[string]time.Time{"dirty": spell, "unpushed": spell, "reviewing": spell, "clean": spell, "fresh": now.Add(-10 * time.Minute), "unread": spell})
	agents["busy"] = Agent{Name: "busy", State: contract.Working, IdleSince: spell}
	found, unread := Quiet(context.Background(), f, agents, reads, nil, nil)
	got := map[string]Finding{}
	for _, fd := range found {
		got[fd.Agent] = fd
	}
	if len(got) != 3 || len(unread) != 0 {
		t.Fatalf("found %+v, unread %v; want dirty, unpushed and reviewing", found, unread)
	}
	if fd := got["dirty"]; fd.Lead != "lead-b" || fd.Kind != QuietOnLive || !fd.Since.Equal(spell) || fd.Operator {
		t.Errorf("dirty: %+v", fd)
	}
	if fd := got["reviewing"]; fd.Lead != "" || !fd.Operator || fd.Detail == "" {
		t.Errorf("an agent whose lead is the operator, on its open pull request: %+v", fd)
	}
	if len(forge.asked) != 1 {
		t.Errorf("the pull requests were read %d times, want once a repo", len(forge.asked))
	}

	var posted []string
	dp := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now },
		Post: func(_ paths.Dirs, _, agent string, _ spec.InboxNote) error {
			posted = append(posted, agent)
			return nil
		}}
	one := []Finding{got["dirty"]}
	for range 2 {
		if _, err := Round(context.Background(), "acme", one, dp); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 1 || posted[0] != "lead-b" {
		t.Errorf("two rounds of one spell posted to %v, want lead-b once", posted)
	}
	if _, err := Round(context.Background(), "acme", nil, dp); err != nil {
		t.Fatal(err)
	}
	again := got["dirty"]
	again.Since = now.Add(-35 * time.Minute)
	if _, err := Round(context.Background(), "acme", []Finding{again}, dp); err != nil || len(posted) != 2 {
		t.Errorf("a new idle spell after the agent moved: %v, posted %v", err, posted)
	}

	forge.err = errors.New("gh: rate limited")
	forge.asked = nil
	if _, unread := Quiet(context.Background(), f, idle(map[string]time.Time{"reviewing": spell}), reads, nil, nil); len(unread) != 1 {
		t.Errorf("unread pull requests were not said: %v", unread)
	}
}
