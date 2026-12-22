package observe_test

import (
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The sessions beside an agent are those that run, or may, in its folder or
// below it and are not its own. One that ended is not, nor a finished
// background one, nor one at work in the folder of another agent that is in or
// below this one, as in a folder that holds the agents'.
//
// What it costs when this fails: a folder is deleted under a session that
// runs, or an agent whose folder holds the others' can never be pruned.
func TestTheSessionsBesideAnAgent(t *testing.T) {
	t.Parallel()
	fleet := filepath.Join(isolate.TempDir(t), "fleet")
	at := func(names ...string) string { return filepath.Join(append([]string{fleet}, names...)...) }
	cands := []contract.Candidate{
		{Agent: "hub", Dir: fleet},
		{Agent: "builder", Dir: at("agents", "builder"), Binding: &spec.Binding{SessionID: "s-builder"}},
		{Agent: "scout", Dir: at("agents", "scout"), Binding: &spec.Binding{SessionID: "s-scout"}},
		{Agent: "nowhere"},
	}
	alive := func(pid int, _ string) spec.Tri {
		switch pid {
		case 8:
			return spec.Unread
		case 9:
			return spec.No
		}
		return spec.Yes
	}
	// builder's own session runs too, so one more in its folder is not taken for it
	own := spec.SessionRead{Record: spec.Session{PID: 1, SessionID: "s-builder", Cwd: at("agents", "builder")}}
	for _, c := range []struct {
		name, agent string
		s           spec.Session
		err         error
		want        spec.Tri // No for none
	}{
		{"its own session", "builder", spec.Session{PID: 7, SessionID: "s-builder", Cwd: at("agents", "builder")}, nil, spec.No},
		{"another in its very folder", "builder", spec.Session{PID: 7, SessionID: "s-1", Cwd: at("agents", "builder")}, nil, spec.Yes},
		{"one below it", "builder", spec.Session{PID: 7, SessionID: "s-1", Cwd: at("agents", "builder", "docs")}, nil, spec.Yes},
		{"one below it, its life unread", "builder", spec.Session{PID: 8, SessionID: "s-1", Cwd: at("agents", "builder", "docs")}, nil, spec.Unread},
		{"one below it that ended", "builder", spec.Session{PID: 9, SessionID: "s-1", Cwd: at("agents", "builder", "docs")}, nil, spec.No},
		{"a finished background one", "builder", spec.Session{SessionID: "s-1", BgState: "done", Cwd: at("agents", "builder", "docs")}, nil, spec.No},
		{"one whose folder can't be told", "builder", spec.Session{PID: 7, SessionID: "s-1", Cwd: "docs"}, nil, spec.Yes},
		{"one that could not be read", "builder", spec.Session{PID: 7, Cwd: at("agents", "builder", "docs")}, filepath.ErrBadPattern, spec.No},
		{"one beside its folder", "builder", spec.Session{PID: 7, SessionID: "s-1", Cwd: at("agents", "builder-2")}, nil, spec.No},
		{"another agent's, below it", "builder", spec.Session{PID: 7, SessionID: "s-scout", Cwd: at("agents", "builder", "docs")}, nil, spec.Yes},
		{"another agent's, in its own folder below", "hub", spec.Session{PID: 7, SessionID: "s-scout", Cwd: at("agents", "scout")}, nil, spec.No},
		{"nobody's, in another agent's folder below", "hub", spec.Session{PID: 7, SessionID: "s-1", Cwd: at("agents", "scout", "docs")}, nil, spec.No},
		{"nobody's, below it and in no agent's", "hub", spec.Session{PID: 7, SessionID: "s-1", Cwd: at("docs")}, nil, spec.Yes},
		{"an agent with no folder", "nowhere", spec.Session{PID: 7, SessionID: "s-1", Cwd: at("docs")}, nil, spec.No},
	} {
		got := observe.BesideIn(c.agent, []spec.SessionRead{own, {Record: c.s, Err: c.err}}, cands, alive)
		switch {
		case c.want == spec.No && len(got) != 0:
			t.Errorf("%s: %+v, want none", c.name, got)
		case c.want != spec.No && (len(got) != 1 || got[0].Runs != c.want || got[0].Session.PID != c.s.PID):
			t.Errorf("%s: %+v, want it, runs %v", c.name, got, c.want)
		}
	}
}
