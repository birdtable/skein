package observe

import (
	"context"
	"errors"
	"slices"
	"testing"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// made is a fleet of three with every source read: hub runs and is bound,
// builder-2 a person stopped after a clean end, and builder-3 never ran.
func made() (Sources, Roster) {
	pid := 4101
	return Sources{
		Sessions: func(context.Context) ([]spec.SessionRead, []string, []string) {
			return []spec.SessionRead{
				{Record: spec.Session{PID: pid, SessionID: "s-hub", Cwd: "/acme/hub", Status: spec.StatusBusy}},
				{Record: spec.Session{PID: 4999, SessionID: "s-other", Cwd: "/elsewhere", Status: spec.StatusIdle}},
			}, nil, nil
		},
		Alive: runs,
		Binding: func(_ context.Context, _ paths.Dirs, _, agent string) (spec.Binding, error) {
			if agent == "hub" {
				return spec.Binding{SessionID: "s-hub", PID: &pid}, nil
			}
			return spec.Binding{}, spec.ErrNoBinding
		},
		Ledger: func(context.Context) (func(string) (spec.Tri, spec.Tri), error) {
			return func(agent string) (ran, clean spec.Tri) {
				switch agent {
				case "hub":
					return spec.Yes, spec.No
				case "builder-2":
					return spec.Yes, spec.Yes
				}
				return spec.No, spec.Unread
			}, nil
		},
		Stopped: func(context.Context) (map[string]bool, error) { return map[string]bool{"builder-2": true}, nil },
		Hooks: func(_ context.Context, found map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
			out := map[string]*contract.HookReading{}
			for _, id := range SessionsOf(found) {
				out[id] = &contract.HookReading{Session: id}
			}
			return out, nil
		},
		Untrusted: func(dir string) string { return "root of " + dir },
	}, Roster{Project: "acme", Members: []observed.Member{
		{Name: "hub", Dir: "/acme/hub"}, {Name: "builder-2", Dir: "/acme/builder-2"}, {Name: "builder-3", Dir: "/acme/builder-3"}}}
}

// Gather gives each member what every source said of it, and a source that
// was not read, for an error or for no reader, is unread on every agent.
//
// What it costs when this fails: an agent whose history could not be read
// reads as one that never ran, and is started a second time.
func TestGather(t *testing.T) {
	t.Parallel()
	broken := errors.New("skein is not up")

	t.Run("every source read", everySourceRead)

	for _, c := range []struct {
		name  string
		spoil func(*Sources)
		// unread is whether g marks the source, and state builder-3's, which
		// a source read as empty would make not started.
		unread func(Gathered) bool
		state  contract.State
	}{
		{"unread ledger", func(s *Sources) {
			s.Ledger = func(context.Context) (func(string) (spec.Tri, spec.Tri), error) { return nil, broken }
		}, func(g Gathered) bool {
			a := g.Agents["builder-3"]
			return errors.Is(g.LedgerErr, broken) && !a.LedgerRead && a.Ran == spec.Unread && a.Clean == spec.Unread
		}, contract.Unknown},
		{"no ledger reader", func(s *Sources) { s.Ledger = nil }, func(g Gathered) bool { return g.LedgerErr != nil && !g.Agents["hub"].LedgerRead }, contract.Unknown},
		{"unread stops", func(s *Sources) {
			s.Stopped = func(context.Context) (map[string]bool, error) { return nil, broken }
		}, func(g Gathered) bool { return errors.Is(g.StoppedErr, broken) }, contract.NotStarted},
		{"no stops reader", func(s *Sources) { s.Stopped = nil }, func(g Gathered) bool { return g.StoppedErr != nil }, contract.NotStarted},
		{"unread hook events", func(s *Sources) {
			s.Hooks = func(context.Context, map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
				return nil, broken
			}
		}, func(g Gathered) bool { return errors.Is(g.HooksErr, broken) && g.Agents["hub"].Hook == nil }, contract.NotStarted},
		{"no hook reader", func(s *Sources) { s.Hooks = nil }, func(g Gathered) bool { return g.HooksErr != nil }, contract.NotStarted},
		{"no session reader", func(s *Sources) { s.Sessions = nil }, func(g Gathered) bool { return len(g.SessionsUnread) == 1 }, contract.NotStarted},
		{"no process table", func(s *Sources) { s.Alive = nil }, func(g Gathered) bool { return g.Agents["hub"].Alive == spec.Unread }, contract.NotStarted},
		{"no binding reader", func(s *Sources) { s.Binding = nil }, func(g Gathered) bool { return g.Agents["builder-3"].BindingErr != nil }, contract.Unknown},
		{"one binding unread", func(s *Sources) {
			was := s.Binding
			s.Binding = func(ctx context.Context, d paths.Dirs, project, agent string) (spec.Binding, error) {
				if agent == "hub" {
					return spec.Binding{}, broken
				}
				return was(ctx, d, project, agent)
			}
		}, func(g Gathered) bool {
			return errors.Is(g.Agents["hub"].BindingErr, broken) && g.Agents["builder-3"].BindingErr == nil
		}, contract.NotStarted},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, r := made()
			c.spoil(&s)
			g := Gather(t.Context(), s, r)
			if !c.unread(g) {
				t.Errorf("not marked unread: %+v", g)
			}
			if got := Derive(g.Agents["builder-3"], g.Project, s.Alive, observed.Drift{}); got.State != c.state {
				t.Errorf("builder-3 reads %s (%s), want %s", got.State, got.Why, c.state)
			}
		})
	}
}

// everySourceRead holds each member of made to what its sources said of it.
func everySourceRead(t *testing.T) {
	t.Parallel()
	s, r := made()
	g := Gather(t.Context(), s, r)
	if err := errors.Join(g.LedgerErr, g.StoppedErr, g.HooksErr); err != nil || len(g.SessionsUnread) != 0 {
		t.Errorf("a source reads as unread: %v %v", err, g.SessionsUnread)
	}
	type said struct {
		bound, held, ledger bool
		sessions            int
		alive, ran, clean   spec.Tri
		hook, root          string
	}
	for name, want := range map[string]said{
		"hub":       {bound: true, ledger: true, sessions: 1, alive: spec.Yes, ran: spec.Yes, clean: spec.No, hook: "s-hub", root: "root of /acme/hub"},
		"builder-2": {held: true, ledger: true, ran: spec.Yes, clean: spec.Yes, root: "root of /acme/builder-2"},
		"builder-3": {ledger: true, ran: spec.No, root: "root of /acme/builder-3"},
	} {
		a := g.Agents[name]
		got := said{bound: a.Binding != nil, held: a.Held, ledger: a.LedgerRead, sessions: len(a.Records), alive: a.Alive, ran: a.Ran, clean: a.Clean, root: a.Untrusted()}
		if a.Hook != nil {
			got.hook = a.Hook.Session
		}
		if got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	if len(g.Project.Unmatched) != 1 || g.Project.Unmatched[0].Record.SessionID != "s-other" {
		t.Errorf("the session no agent has: %+v", g.Project.Unmatched)
	}
	if len(g.Agents) != 3 || len(g.Candidates) != 3 || g.Candidates[2].Agent != "builder-3" {
		t.Errorf("the members: %+v %+v", g.Agents, g.Candidates)
	}
}

// Gather lists the transcripts of an agent alone they decide: one with no
// record, no binding and no start in the ledger. A transcript of a session
// no agent has is not the agent's, and one in a folder two agents work in is
// neither's.
//
// What it costs when this fails: an agent that ran before the ledger did
// reads as one that never ran, or every status lists every agent's folder.
func TestGatherListsTranscriptsWhereTheyDecide(t *testing.T) { // B-617
	t.Parallel()
	for _, c := range []struct {
		name     string
		sessions []string
		err      error
		spoil    func(*Sources, *Roster)
		asked    []string
		state    contract.State
	}{
		{name: "one listed", sessions: []string{"s-old"}, asked: []string{"/acme/builder-3"}, state: contract.Unknown},
		{name: "none listed", asked: []string{"/acme/builder-3"}, state: contract.NotStarted},
		{name: "a session no agent has", sessions: []string{"s-other"}, asked: []string{"/acme/builder-3"}, state: contract.NotStarted},
		{name: "not read", err: errors.New("permission denied"), asked: []string{"/acme/builder-3"}, state: contract.NotStarted},
		{name: "a folder two agents work in", sessions: []string{"s-old"}, asked: []string{"/acme/hub"}, state: contract.NotStarted,
			spoil: func(_ *Sources, r *Roster) { r.Members[2].Dir = "/acme/hub" }},
		{name: "its binding unread", sessions: []string{"s-old"}, state: contract.Unknown, spoil: func(s *Sources, _ *Roster) {
			s.Binding = func(context.Context, paths.Dirs, string, string) (spec.Binding, error) {
				return spec.Binding{}, errors.New("skein is not up")
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, r := made()
			var asked []string
			s.Transcripts = func(_ context.Context, dir string) ([]string, error) {
				asked = append(asked, dir)
				return slices.Clone(c.sessions), c.err
			}
			if c.spoil != nil {
				c.spoil(&s, &r)
			}
			g := Gather(t.Context(), s, r)
			if !slices.Equal(asked, c.asked) {
				t.Errorf("listed %v, want %v", asked, c.asked)
			}
			if got := Derive(g.Agents["builder-3"], g.Project, s.Alive, observed.Drift{}); got.State != c.state {
				t.Errorf("builder-3 reads %s (%s), want %s", got.State, got.Why, c.state)
			}
		})
	}
}
