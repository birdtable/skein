package hooks

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// inboxAt is a Watcher at one path, or none when its path can't be read.
type inboxAt struct{ path string }

func (inboxAt) Name() string { return "inbox" }
func (w inboxAt) Path(project, agent string) (string, error) {
	if w.path == "" {
		return "", errors.New("no state folder")
	}
	return w.path, nil
}
func (inboxAt) Wake(Env, spec.Event) (string, error) { return "", nil }

// a start is the stores one SessionStart writes to, and what it wrote.
type start struct {
	d        Deps
	bindings []bound.Binding
	events   []event.Event
}

func newStart(agent string) *start {
	s := &start{}
	s.d = Deps{
		Env:      Env{Project: "acme", Agent: agent, Config: "3f2a9c1d0e4b"},
		Now:      func() time.Time { return time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC) },
		Load:     func(string) (*Project, error) { return &Project{Tree: &config.Tree{}}, nil },
		Brief:    func(_ context.Context, _ *Project, agent string) string { return "you are          " + agent },
		Watchers: []Watcher{inboxAt{path: "/state/agents/" + agent + "/inbox.jsonl"}},
		Record:   func(_ paths.Dirs, e event.Event) error { s.events = append(s.events, e); return nil },
		Bind:     func(_ paths.Dirs, b bound.Binding) error { s.bindings = append(s.bindings, b); return nil },
	}
	return s
}

func (s *start) run(ev spec.Event) spec.Reply {
	s.bindings, s.events = nil, nil
	return SessionStart(context.Background(), ev, s.d)
}

// SessionStart writes the binding with the start's config hash, records
// session.start with it, and hands back the brief and the inbox to watch as
// one Reply (D29, D7, D25). The cases are brief_test.go's in internal/hook,
// held here without the runtime's encoding: B-461's adopted session, B-494's
// closed adoption and G-624's account, each asserting what it does there.
//
// What it costs when this fails: an agent starts unbriefed or unbound, an
// adoption is lost to a resume skein ran in error, or a /clear forgets the
// account a command chose.
func TestSessionStartReturnsTheBindingAndTheBriefAsAReply(t *testing.T) {
	t.Parallel()
	t.Run("binds, records and briefs", startBindsRecordsAndBriefs)
	t.Run("an adopted session keeps its binding while it runs", startKeepsAnAdoptedBinding)
	t.Run("a closed adoption keeps its path across starts", startKeepsAClosedAdoptionsPath)
	t.Run("binds the account and a clear keeps it", startBindsTheAccount)
}

// startBindsRecordsAndBriefs is a plain start, and an instance's, which binds
// no roster agent.
func startBindsRecordsAndBriefs(t *testing.T) {
	t.Parallel()
	s := newStart("builder-2")
	r := s.run(spec.Event{Session: "s1", Transcript: "/h/t.jsonl", Cwd: "/w", Source: "startup", Model: "sonnet"})
	if len(s.bindings) != 1 || s.bindings[0].Config != "3f2a9c1d0e4b" || s.bindings[0].SessionID != "s1" {
		t.Errorf("%+v", s.bindings)
	}
	if len(s.events) != 1 || s.events[0].Kind != event.SessionStart || s.events[0].Str("config") != "3f2a9c1d0e4b" || s.events[0].Str("model") != "sonnet" {
		t.Errorf("%+v", s.events)
	}
	if r.Brief != "you are          builder-2" || len(r.Watch) != 1 || r.Watch[0] != "/state/agents/builder-2/inbox.jsonl" {
		t.Errorf("%+v", r)
	}
	s.d.Env.InstanceOf = "reviewer"
	s.run(spec.Event{})
	if len(s.bindings) != 0 {
		t.Error("an instance wrote a roster agent's binding")
	}
}

// B-461: a session adopted as the hub keeps its binding while its
// process runs; once it has ended, a start through skein takes it over.
func startKeepsAnAdoptedBinding(t *testing.T) {
	t.Parallel()
	s := newStart("hub")
	ends := "Tue Oct 21 09:00:00 2026"
	s.d.Alive = func(pid int, start string) spec.Tri {
		if pid == 4242 && start == ends {
			return spec.Yes
		}
		return spec.No
	}
	pid := 4242
	adopted := bound.Binding{Project: "acme", Agent: "hub", SessionID: "8e849c56", PID: &pid, PIDStart: "Tue Oct 21 09:00:00 2026", Source: bound.SourceAdopt}
	s.d.Bound = func(paths.Dirs, string, string) (bound.Binding, error) { return adopted, nil }
	s.d.Env.PID = 5151
	resume := spec.Event{Session: "8e849c56", Transcript: "/h/t.jsonl", Cwd: "/w", Source: "resume"}
	s.run(resume)
	if len(s.bindings) != 0 {
		t.Errorf("a resume in another process took the adopted hub's binding: %+v", s.bindings)
	}
	if len(s.events) != 1 || s.events[0].Str("binding") != "kept: adopted session 8e849c56 still runs" {
		t.Errorf("the start does not say the binding was kept: %+v", s.events)
	}
	s.d.Env.PID = 4242
	if s.run(resume); len(s.bindings) != 1 {
		t.Errorf("the adopted process itself could not bind: %+v", s.bindings)
	}
	s.d.Env.PID, ends = 5151, "Tue Oct 21 17:00:00 2026"
	if s.run(resume); len(s.bindings) != 1 || s.bindings[0].Source != "resume" {
		t.Errorf("an adoption whose process ended held the agent: %+v", s.bindings)
	}
	adopted.Source, ends = "startup", "Tue Oct 21 09:00:00 2026"
	if s.run(resume); len(s.bindings) != 1 {
		t.Errorf("a binding adopt did not write held the agent: %+v", s.bindings)
	}
}

// B-494: a session adopt --closed bound resumes by its transcript's
// path on every start, and takes its own once the id changes.
func startKeepsAClosedAdoptionsPath(t *testing.T) {
	t.Parallel()
	s := newStart("hub")
	was := bound.Binding{Project: "acme", Agent: "hub", SessionID: "8e849c56", Transcript: "/old/home/projects/-gone/8e849c56.jsonl", Source: bound.SourceAdoptClosed}
	s.d.Bound = func(paths.Dirs, string, string) (bound.Binding, error) { return was, nil }
	for i := range 2 {
		s.run(spec.Event{Session: "8e849c56", Transcript: "/new/home/projects/-here/8e849c56.jsonl", Cwd: "/w", Source: "resume"})
		if len(s.bindings) != 1 || s.bindings[0].Source != bound.SourceAdoptClosed || s.bindings[0].Transcript != was.Transcript {
			t.Fatalf("start %d lost the path: %+v", i+1, s.bindings)
		}
		was = s.bindings[0]
	}
	s.run(spec.Event{Session: "11111111", Transcript: "/new/home/projects/-here/11111111.jsonl", Cwd: "/w", Source: "clear"})
	if len(s.bindings) != 1 || s.bindings[0].Source != "clear" || s.bindings[0].Transcript != "/new/home/projects/-here/11111111.jsonl" {
		t.Errorf("a new session id kept the old path: %+v", s.bindings)
	}
}

// G-624: the binding says which home and account the session runs on
// and whether a command chose it, and a /clear writes the same again.
func startBindsTheAccount(t *testing.T) {
	t.Parallel()
	s := newStart("builder-2")
	s.d.Env = EnvFrom(func(k string) string {
		return map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2", "SKEIN_HOME": "work", "SKEIN_ACCOUNT": "work", "SKEIN_ACCOUNT_BY": "command"}[k]
	})
	for _, src := range []string{"startup", "clear"} {
		s.run(spec.Event{Session: "s-" + src, Cwd: "/w", Source: src})
		if len(s.bindings) != 1 || s.bindings[0].Home != "work" || s.bindings[0].Account != "work" || s.bindings[0].AccountBy != "command" {
			t.Errorf("%s: %+v", src, s.bindings)
		}
	}
}

// A project skein cannot read is briefed on nothing, but its inbox is still
// watched: the path needs no config (#290, B-561).
//
// What it costs when this fails: a session whose roster is broken never
// wakes for a note, the one channel left to tell it so.
func TestAnUnreadableProjectStillWatchesTheInbox(t *testing.T) {
	t.Parallel()
	s := newStart("builder-2")
	s.d.Load = func(string) (*Project, error) { return nil, errors.New("skein.toml: refused") }
	briefed := false
	s.d.Brief = func(context.Context, *Project, string) string { briefed = true; return "a brief" }
	r := s.run(spec.Event{})
	if briefed || r.Brief != "" || len(r.Watch) != 1 || r.Watch[0] != "/state/agents/builder-2/inbox.jsonl" {
		t.Errorf("briefed %v: %+v", briefed, r)
	}
	if len(s.events) != 1 || s.events[0].Kind != event.SessionStart {
		t.Errorf("the start was not recorded: %+v", s.events)
	}
}

// TestASessionStartPutsTheShimsFolderFirst: a start of an agent has the
// forge program's shim put in the agent's shims folder and hands that
// folder back as the session's Path; a start whose shim cannot be made, or
// of a build that wires none, hands back no Path and starts all the same
// (#3586, R9).
//
// What it costs when this fails: no agent's call of the forge is counted,
// or a shim that cannot be made stops the session's start.
func TestASessionStartPutsTheShimsFolderFirst(t *testing.T) {
	t.Parallel()
	s := newStart("builder-2")
	s.d.Dirs = paths.Dirs{State: "/state"}
	var made []string
	s.d.Shim = func(dir string) error { made = append(made, dir); return nil }
	r := s.run(spec.Event{Session: "s1", Source: "startup"})
	want, err := s.d.Dirs.Shims("acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Path) != 1 || r.Path[0] != want || len(made) != 1 || made[0] != want {
		t.Errorf("Path %q, shim made in %q; want both %s", r.Path, made, want)
	}
	s.d.Shim = func(string) error { return errors.New("read-only") }
	if r := s.run(spec.Event{Session: "s1", Source: "startup"}); len(r.Path) != 0 || r.Brief == "" {
		t.Errorf("a shim not made: Path %q, brief %q; want no Path and the brief", r.Path, r.Brief)
	}
	s.d.Shim = nil
	if r := s.run(spec.Event{Session: "s1", Source: "startup"}); len(r.Path) != 0 {
		t.Errorf("no shim wired: Path %q, want none", r.Path)
	}
}
