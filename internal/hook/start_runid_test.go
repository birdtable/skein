package hook

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// SessionStart writes the run id the launch passed in
// SKEIN_RUN into the binding, and none when the launch passed none: unread,
// never a made-up id. A resume, as after a park, keeps the run the
// binding already holds; a resume with none held takes the launch's.
//
// What it costs when this fails: a stop or a park, each in another process,
// reads no run for the session it closes, or a run that was never started.
func TestBindingRunIDFromTheLaunch(t *testing.T) {
	const start = `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"startup"}`
	const resume = `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"resume"}`
	if got := EnvFrom(func(k string) string { return map[string]string{EnvRun: "01JDQ8Z4XKV3MW0000000000AA"}[k] }).Run; got != "01JDQ8Z4XKV3MW0000000000AA" {
		t.Errorf("SKEIN_RUN read as %q", got)
	}
	for _, c := range []struct {
		name, input, passed string
		held                *state.Binding
		want                string
	}{
		{"a start with a run", start, "01JDQ8Z4XKV3MW0000000000AA", nil, "01JDQ8Z4XKV3MW0000000000AA"},
		{"a start with none: unread", start, "", nil, ""},
		{"a resume keeps the run it holds", resume, "01JDQ9000000000000000000BB", &state.Binding{SessionID: "8e849c56", RunID: "01JDQ8Z4XKV3MW0000000000AA"}, "01JDQ8Z4XKV3MW0000000000AA"},
		{"a resume with none held takes the launch's", resume, "01JDQ9000000000000000000BB", &state.Binding{SessionID: "8e849c56"}, "01JDQ9000000000000000000BB"},
		{"a resume with neither: unread", resume, "", &state.Binding{SessionID: "8e849c56"}, ""},
	} {
		x := newFixture(t, "hub", "building")
		x.d.Env.Run = c.passed
		x.d.Bound = func(paths.Dirs, string, string) (state.Binding, error) {
			if c.held == nil {
				return state.Binding{}, errors.New("no binding")
			}
			return *c.held, nil
		}
		x.run("SessionStart", "", c.input)
		if len(x.bindings) != 1 || x.bindings[0].RunID != c.want {
			t.Errorf("%s: %+v, want runId %q", c.name, x.bindings, c.want)
		}
	}
}

// SessionStart reads and writes the agent's binding under the folders its
// run read at its start, handed to the binding's store, never under none
// (#3455).
//
// What it costs when this fails: a session's binding is written under
// another state folder than the one status and stop read, and the agent
// reads as down while it runs.
func TestSessionStartBindsUnderTheRunsFolders(t *testing.T) { //nolint:paralleltest // serial: its fixture sets XDG_STATE_HOME and XDG_DATA_HOME
	x := newFixture(t, "hub", "building")
	var asked []paths.Dirs
	x.d.Bound = func(d paths.Dirs, _, _ string) (state.Binding, error) {
		asked = append(asked, d)
		return state.Binding{SessionID: "8e849c56"}, nil
	}
	x.d.Bind = func(d paths.Dirs, b state.Binding) error {
		asked = append(asked, d)
		x.bindings = append(x.bindings, b)
		return nil
	}
	x.run("SessionStart", "", `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"resume"}`)
	if len(x.bindings) != 1 || len(asked) < 2 {
		t.Fatalf("SessionStart read and wrote the binding %d times in all, wrote %d", len(asked), len(x.bindings))
	}
	for _, d := range asked {
		if d != x.d.Dirs {
			t.Errorf("the binding was reached under %+v, want the run's folders %+v", d, x.d.Dirs)
		}
	}
}

// The machine's binding store writes a SessionStart's binding under the
// folders its run read at its start, never under the environment's (#3455).
//
// What it costs when this fails: a session's binding is written under
// another state folder than the one status and stop read, and the agent
// reads as down while it runs.
func TestTheMachinesBindWritesUnderTheRunsFolders(t *testing.T) { //nolint:paralleltest // serial: its fixture sets XDG_STATE_HOME and XDG_DATA_HOME
	x := newFixture(t, "hub", "building")
	env := x.d.Dirs
	x.d.Dirs.State = t.TempDir()
	m := Machine(x.d.Dirs)
	x.d.Bind, x.d.Bound = m.Bind, m.Bound
	x.run("SessionStart", "", `{"session_id":"8e849c56","transcript_path":"/h/t.jsonl","cwd":"/w","source":"startup"}`)
	if b, err := bound.Read(x.d.Dirs, "acme", "hub"); err != nil || b.SessionID != "8e849c56" {
		t.Errorf("no binding under the run's folders %s: %+v %v", x.d.Dirs.State, b, err)
	}
	if _, err := bound.Read(env, "acme", "hub"); !errors.Is(err, state.ErrNoBinding) {
		t.Errorf("a binding was written under the environment's state folder: %v", err)
	}
}
