package watch

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An agent idle at its prompt for quiet_after while it holds live work, work
// no remote has, is told to its lead once a spell; within quiet_after, at
// work, with a clean and pushed folder, or with a folder git can't read, it is
// not, and the forge is never asked. A second round tells nothing, and a new idle spell,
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
		"reviewing": {Branch: "skein/reviewing", Dirty: n(0), Unpushed: n(2)},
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
	now := t0.Add(time.Hour)
	reads := QuietReads{Dirs: d, Git: statusGit{at: at}, After: 30 * time.Minute, Now: now}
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
	found := Quiet(context.Background(), f, agents, reads, nil)
	got := map[string]Finding{}
	for _, fd := range found {
		got[fd.Agent] = fd
	}
	if len(got) != 3 {
		t.Fatalf("found %+v; want dirty, unpushed and reviewing", found)
	}
	if fd := got["dirty"]; fd.Lead != "lead-b" || fd.Kind != QuietOnLive || !fd.Since.Equal(spell) || fd.Operator {
		t.Errorf("dirty: %+v", fd)
	}
	if fd := got["reviewing"]; fd.Lead != "" || !fd.Operator || fd.Detail == "" {
		t.Errorf("an agent whose lead is the operator: %+v", fd)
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

}

// An idle agent's folder is read once for its idle period: the rounds after
// read no git status for it until it works and idles again.
//
// What it costs when this fails: every round of a fleet at rest runs a git
// status, several git processes, for each agent idle past quiet_after.
func TestAQuietAgentsFolderIsReadOnceAnIdlePeriod(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
	f := &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "dirty", ReportsTo: "lead-b", Repo: "acme/shop"}}}
	a, _ := f.Agent("dirty")
	dir, err := f.AgentDir(d, a)
	if err != nil {
		t.Fatal(err)
	}
	two := 2
	var reads atomic.Int64
	now := t0.Add(time.Hour)
	r := QuietReads{Dirs: d, Git: statusGit{at: map[string]spec.Worktree{dir: {Branch: "skein/dirty", Dirty: &two}}, reads: &reads}, After: 30 * time.Minute, Now: now}
	round := func(since time.Time) {
		t.Helper()
		if found := Quiet(context.Background(), f, map[string]Agent{"dirty": {Name: "dirty", State: contract.Idle, IdleSince: since}}, r, nil); len(found) != 1 {
			t.Fatalf("found %+v", found)
		}
	}
	spell := now.Add(-40 * time.Minute)
	for range 3 {
		round(spell)
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("three rounds of one idle period read the folder %d times", n)
	}
	round(now.Add(-35 * time.Minute))
	if n := reads.Load(); n != 2 {
		t.Errorf("a new idle period was not read: %d reads", n)
	}
}

// A round of some agents reads the folder of none of the others: one of
// those an earlier round read as quiet on live work is still found, and one
// not read yet waits for a round that reads it.
//
// What it costs when this fails: an event of one agent runs git in every
// idle agent's folder, or closes the notice of another that is still quiet.
func TestQuietReadsOnlyTheFoldersOfTheRoundsOwnAgents(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
	f := &formation.Formation{Project: "of-acme", Agents: []formation.Agent{{Name: "hub", Repo: "acme/shop"}, {Name: "builder", Repo: "acme/shop"}}}
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	agents, at := map[string]Agent{}, map[string]spec.Worktree{}
	two := 2
	for _, a := range f.Agents {
		dir, err := f.AgentDir(d, a)
		if err != nil {
			t.Fatal(err)
		}
		at[dir] = spec.Worktree{Dirty: &two}
		agents[a.Name] = Agent{Name: a.Name, State: contract.Idle, IdleSince: now.Add(-time.Hour)}
	}
	found := func(of ...string) string {
		var names []string
		for _, q := range Quiet(t.Context(), f, agents, QuietReads{Dirs: d, Git: statusGit{at: at}, Of: of, After: 30 * time.Minute, Now: now}, nil) {
			names = append(names, q.Agent)
		}
		return strings.Join(names, " ")
	}
	for _, c := range []struct {
		of   []string
		want string
	}{{[]string{"hub"}, "hub"}, {[]string{"builder"}, "hub builder"}, {nil, "hub builder"}} {
		if got := found(c.of...); got != c.want {
			t.Errorf("a round of %v found %q quiet, want %q", c.of, got, c.want)
		}
	}
}
